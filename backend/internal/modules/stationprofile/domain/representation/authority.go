package representation

import (
	"slices"
	"strings"

	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

func (w workflow) transferAllowed(x Claim, a Authority) bool {
	if !a.live() || x.ConsentRevision != a.Version {
		return false
	}
	if x.ConsentAuthority == a.ID {
		return true
	}
	v := w.Cases[x.UpheldCase]
	return v.ID != "" && v.State == "UPHELD" && v.Reason == "TRANSFER" && v.Authority == a.ID && v.FollowUp == x.ID && v.Opener == x.Account
}

func (w workflow) authority(c Command) (Result, error) {
	a := w.Authorities[c.Authority]
	if a.ID == "" || !a.live() {
		return Result{}, ErrConflict
	}
	if c.Action == "consent" {
		if !w.canActFor(a) {
			return Result{}, ErrDenied
		}
		x := w.Claims[c.Claim]
		if x.Authority != a.ID || x.Kind != Transfer || !base.ClaimOpen(x.State) || x.Station != a.Station {
			return Result{}, ErrConflict
		}
		x.ConsentAuthority, x.ConsentRevision = a.ID, a.Version
		w.Claims[x.ID] = x
		w.event("claim.transfer.consent", a.ID, "CONSENT", "")
		return Result{ID: a.ID, State: a.State}, nil
	}
	if c.Version != a.Version {
		return Result{}, ErrConflict
	}
	if c.Action == "relinquish" {
		if !w.canActFor(a) || c.Reason != "RELINQUISHED" {
			return Result{}, ErrDenied
		}
		w.finish(a, "REVOKED", c.Reason)
		w.decide(a.ID, "REVOKED", c.Reason, a.Claim)
		return Result{ID: a.ID, State: "REVOKED"}, nil
	}
	if err := w.reviewer(a.Station); err != nil {
		return Result{}, err
	}
	switch c.Action {
	case "suspend":
		if a.State != "ACTIVE" {
			return Result{}, ErrConflict
		}
		if !bounded(c.Message) || !slices.Contains([]string{"IMPERSONATION", "FRAUD", "POWERS", "OPERATOR"}, c.Reason) {
			return Result{}, ErrInvalid
		}
		a.State = "SUSPENDED"
		w.notify(a.Organization, a.ID, "CONTEST_AVAILABLE")
	case "restore":
		if a.State != "SUSPENDED" || c.Reason != "EVIDENCE" {
			return Result{}, ErrConflict
		}
		v := w.Facts.Rechecks[a.ID]
		a.State = "ACTIVE"
		if !v.Independent || v.Version != a.Version || v.Station != a.Station || v.OperatorRevision != a.Revision || v.Entity != a.Entity || v.EntityRevision != w.Facts.Entities[a.Entity].Revision ||
			v.Checked.Before(a.Decided) || v.Checked.After(w.Now) || !w.Now.Before(v.Checked.Add(base.ProofRetention)) || !w.applicable(a) {
			return Result{}, ErrEvidence
		}
	case "revoke":
		if !bounded(c.Message) || !slices.Contains([]string{"SUCCESSION", "CLOSURE", "LEGAL_ENTITY", "IMPERSONATION", "FRAUD", "POWERS"}, c.Reason) {
			return Result{}, ErrInvalid
		}
		station, e := w.Facts.Stations[a.Station], w.Facts.Entities[a.Entity]
		if c.Reason == "CLOSURE" && (station.Open || station.ClosedAt.IsZero() || w.Now.Before(station.ClosedAt.AddDate(0, 0, 90))) ||
			c.Reason == "LEGAL_ENTITY" && (e.Verified || e.UnverifiedAt.IsZero() || w.Now.Before(e.UnverifiedAt.AddDate(0, 0, 30))) ||
			c.Reason == "SUCCESSION" && (station.Revision == a.Revision || station.Operator == a.Operator) {
			return Result{}, ErrConflict
		}
		a.State = "REVOKED"
	default:
		return Result{}, ErrInvalid
	}
	a.Decider, a.Decided, a.Reason = w.actor, w.Now, c.Reason
	a.Version++
	w.Authorities[a.ID] = a
	w.decide(a.ID, a.State, c.Reason, a.Claim)
	w.Decisions[len(w.Decisions)-1].Explanation = c.Message
	w.event("claim.authority."+strings.ToLower(a.State), a.ID, c.Reason, "")
	w.notify(a.Organization, a.ID, c.Reason)
	return Result{ID: a.ID, State: a.State, Version: a.Version}, nil
}

// A delegated assignment is always rooted in a current, permanent station
// administrator. Organization roles are deliberately absent from this test.
func (w workflow) active(g Assignment, a Authority) bool {
	if g.ID == "" || g.Authority != a.ID || !a.live() || !g.Ended.IsZero() || !w.current(g.Member) || w.Facts.Members[g.Member].Organization != a.Organization {
		return false
	}
	if g.Delegator == "" {
		return g.Until.IsZero()
	}
	root := w.Team[g.Delegator]
	return w.Now.Before(g.Until) && root.Delegator == "" && root.Role == Admin && w.active(root, a)
}

func (w workflow) expireAssignments() {
	for id, g := range w.Team {
		a := w.Authorities[g.Authority]
		if !g.Ended.IsZero() || w.active(g, a) {
			continue
		}
		g.Ended = w.Now
		w.Team[id] = g
		a.TeamVersion++
		w.Authorities[a.ID] = a
		w.event("claim.team.ended", id, "NO_LONGER_EFFECTIVE", g.Delegator)
		if g.Role == Admin && g.Delegator == "" && a.live() && !w.hasAdmin(a, "") {
			w.notify(a.Organization, a.ID, "RECOVERY_REQUIRED")
		}
	}
}

func wireRole(role string) string {
	switch role {
	case Admin:
		return "administrator"
	case Manager:
		return "manager"
	case Attendant:
		return "attendant"
	default:
		return ""
	}
}

func (w workflow) status(a Authority) (Result, error) {
	allowed := w.canActFor(a)
	for _, g := range w.Team {
		if g.Member == w.By.Membership && w.active(g, a) {
			allowed = true
			break
		}
	}
	if !allowed {
		return Result{}, ErrDenied
	}
	return Result{ID: a.ID, State: a.State, Reason: a.Reason, Deadline: a.Until, Allowed: w.applicable(a), Version: a.Version}, nil
}

func (w workflow) team(c Command) (Result, error) {
	a := w.Authorities[c.Authority]
	if c.Action == "use" {
		if !w.applicable(a) {
			return Result{Reason: "AUTHORITY_NOT_APPLICABLE"}, nil
		}
		g := w.Team[c.Assignment]
		scopes, err := base.ScopesForRole(wireRole(g.Role))
		scope := c.Scope
		switch scope {
		case "stn.price.publish", "stn.profile.edit", "stn.reply.official":
			scope = strings.TrimPrefix(scope, "stn.")
		}
		if err != nil || !w.active(g, a) || g.Member != w.By.Membership || !slices.Contains(scopes, scope) {
			return Result{Reason: "FORBIDDEN"}, nil
		}
		var delegation string
		if g.Delegator != "" {
			delegation = g.ID
		}
		w.event("claim.team.used", g.ID, c.Scope, delegation)
		return Result{Allowed: true}, nil
	}
	if !w.applicable(a) || w.member.Organization != a.Organization {
		return Result{}, ErrDenied
	}
	var admin Assignment
	for _, v := range w.Team {
		if v.Member == w.By.Membership && v.Role == Admin && v.Delegator == "" && w.active(v, a) {
			admin = v
			break
		}
	}
	if admin.ID == "" {
		return Result{}, ErrDenied
	}
	if c.TeamVersion != a.TeamVersion {
		return Result{}, ErrConflict
	}
	var id string
	if c.Action == "assign" {
		if !w.current(c.Member) || w.Facts.Members[c.Member].Organization != a.Organization {
			return Result{}, ErrDenied
		}
		if wireRole(c.Role) == "" {
			return Result{}, ErrInvalid
		}
		for _, g := range w.Team {
			if g.Member == c.Member && w.active(g, a) {
				return Result{}, ErrConflict
			}
		}
		var parent string
		if c.Temporary {
			if !c.Until.After(w.Now) || c.Until.After(w.Now.AddDate(0, 0, 90)) || c.Until.After(a.Until) {
				return Result{}, ErrInvalid
			}
			parent = admin.ID
		} else if !c.Until.IsZero() {
			return Result{}, ErrInvalid
		}
		id = w.assign(&a, c.Member, c.Role, parent, c.Until)
	} else {
		g := w.Team[c.Assignment]
		if !w.active(g, a) {
			return Result{}, ErrMissing
		}
		if g.Role == Admin && g.Delegator == "" && !w.hasAdmin(a, g.ID) {
			return Result{}, ErrLast
		}
		g.Ended = w.Now
		w.Team[g.ID] = g
		a.TeamVersion++
		id = g.ID
		w.event("claim.team.ended", id, "REVOKED", g.Delegator)
	}
	w.Authorities[a.ID] = a
	w.expireAssignments()
	return Result{ID: id, Version: w.Authorities[a.ID].TeamVersion}, nil
}
