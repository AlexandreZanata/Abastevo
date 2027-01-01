package representation

import (
	"slices"
	"strings"
	"time"

	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// The reviewer sees a digest of the complete competing set. A decision must
// repeat that digest under the lock, including current external revisions.
func (w workflow) snapshot(station string) string {
	set := map[string]any{"station": w.Facts.Stations[station]}
	for _, x := range w.Claims {
		if x.Station == station && base.ClaimOpen(x.State) {
			set["claim:"+x.ID] = []any{x, w.Facts.Evidence[x.Proof], w.Facts.Members[x.Member], w.Facts.Entities[x.Entity], w.Facts.Organizations[x.Organization]}
		}
	}
	for _, a := range w.Authorities {
		if a.Station == station && a.live() {
			set["authority:"+a.ID] = a
		}
	}
	for _, v := range w.Cases {
		if v.Station == station && (v.State == "OPEN" || v.State == "UNDER_REVIEW") {
			set["case:"+v.ID] = v
		}
	}
	return digest(set)
}

func (w workflow) review(c Command) (Result, error) {
	x, ok := w.Claims[c.Claim]
	if !ok {
		return Result{}, ErrMissing
	}
	if err := w.reviewer(x.Station); err != nil {
		return Result{}, err
	}
	if x.State != "in_review" {
		return Result{}, ErrConflict
	}
	snap := w.snapshot(x.Station)
	if c.Action == "inspect" {
		return Result{ID: x.ID, State: x.State, Snapshot: snap}, nil
	}
	if c.Seen == "" || c.Seen != snap {
		return Result{}, ErrConflict
	}
	if !bounded(c.Message) || !slices.Contains([]string{"EVIDENCE", "IDENTITY", "POWERS", "OPERATOR", "SIGNATURE"}, c.Reason) {
		return Result{}, ErrInvalid
	}
	switch c.Action {
	case "request_info":
		for _, secret := range []string{"password", "senha", "private key", "chave privada", "pfx", "p12", "bank", "bancári", "certificate bundle"} {
			if strings.Contains(strings.ToLower(c.Message), secret) {
				return Result{}, ErrInvalid
			}
		}
		if c.Days == 0 {
			c.Days = 15
		}
		if c.Days < 7 || c.Days > 30 {
			return Result{}, ErrInvalid
		}
		x.Deadline = w.Now.AddDate(0, 0, c.Days)
		// Never forward arbitrary instructions asking for keys or bank data.
		x.Message = map[string]string{
			"EVIDENCE":  "Clarify which establishment the evidence covers.",
			"IDENTITY":  "Clarify the requesting member's link to the declaration.",
			"POWERS":    "Show the authority to act for this establishment.",
			"OPERATOR":  "Clarify the relation to the operating establishment.",
			"SIGNATURE": "Provide the signed declaration for this request.",
		}[c.Reason]
		w.decide(x.ID, c.Action, c.Reason, snap)
		w.Decisions[len(w.Decisions)-1].Explanation = c.Message
		w.change(x, "needs_information", c.Reason)
		return Result{ID: x.ID, State: "needs_information", Deadline: x.Deadline}, nil
	case "deny":
		x.Message, x.Decider = c.Message, w.actor
		w.decide(x.ID, c.Action, c.Reason, snap)
		w.change(x, "denied", c.Reason)
		return Result{ID: x.ID, State: "denied"}, nil
	}
	if c.Months == 0 {
		c.Months = 12
	}
	if c.Months < 6 || c.Months > 24 {
		return Result{}, ErrInvalid
	}
	s, e := w.Facts.Stations[x.Station], w.Facts.Entities[x.Entity]
	if !s.Open || s.Survivor != "" || s.Revision != x.Revision || s.Operator != x.Operator || !e.Verified || e.Establishment != x.Establishment || e.Organization != x.Organization || w.Facts.Organizations[x.Organization].Status != "ACTIVE" {
		return Result{}, ErrConflict
	}
	if !w.sufficient(x) {
		return Result{}, ErrEvidence
	}
	a, err := w.holder(x.Station)
	if err != nil || a.ID != x.Authority {
		return Result{}, ErrConflict
	}
	previous := a
	if x.Kind == Transfer {
		if !w.transferAllowed(x, a) {
			return Result{}, ErrDenied
		}
		w.finish(a, "REVOKED", "TRANSFER")
	}
	if x.Kind == Initial || x.Kind == Transfer {
		a = Authority{ID: w.NewID(), Station: x.Station, Revision: x.Revision, Operator: x.Operator, Entity: x.Entity, Organization: x.Organization, State: "ACTIVE", Until: w.Now.AddDate(0, c.Months, 0)}
		w.assign(&a, x.Member, Admin, "", time.Time{})
		if x.Kind == Transfer && sameHolder(previous, a) {
			w.carry(previous, &a)
		}
		w.event("claim.authority.granted", a.ID, c.Reason, "")
	} else {
		if !w.applicable(a) || a.Claim != x.Linked || a.Organization != x.Organization {
			return Result{}, ErrConflict
		}
		if x.Kind == Recovery {
			if w.hasAdmin(a, "") {
				return Result{}, ErrConflict
			}
			w.assign(&a, x.Member, Admin, "", time.Time{})
			w.event("claim.authority.recovered", a.ID, c.Reason, "")
		} else {
			a.Until = a.Until.AddDate(0, c.Months, 0)
			a.Reminders = 0
			w.event("claim.authority.revalidated", a.ID, c.Reason, "")
		}
	}
	a.Version++
	a.Claim, a.Decider, a.Decided = x.ID, w.actor, w.Now
	w.Authorities[a.ID] = a
	x.Decider, x.Message = w.actor, ""
	w.decide(x.ID, "approve", c.Reason, snap)
	w.change(x, "approved", c.Reason)
	for _, rival := range w.Claims {
		if rival.Station == x.Station && rival.ID != x.ID && base.ClaimOpen(rival.State) {
			rival.Decider, rival.Message = w.actor, "Another reviewed request established representation."
			w.decide(rival.ID, "deny", "COMPETING", snap)
			w.change(rival, "denied", "COMPETING")
		}
	}
	return Result{ID: a.ID, State: a.State, Version: a.Version}, nil
}

func (w workflow) applicable(a Authority) bool {
	s := w.Facts.Stations[a.Station]
	e := w.Facts.Entities[a.Entity]
	return a.State == "ACTIVE" && w.Now.Before(a.Until) && s.Open && s.Survivor == "" && s.Revision == a.Revision && s.Operator == a.Operator &&
		w.Facts.Organizations[a.Organization].Status == "ACTIVE" && e.Verified && e.Organization == a.Organization
}

func (w workflow) assign(a *Authority, member, role, delegator string, until time.Time) string {
	id := w.NewID()
	w.Team[id] = Assignment{ID: id, Authority: a.ID, Member: member, Role: role, Delegator: delegator, Until: until}
	a.TeamVersion++
	w.event("claim.team.granted", id, role, delegator)
	return id
}

func (w workflow) isAdmin(a Authority, member string) bool {
	for _, g := range w.Team {
		if g.Authority == a.ID && g.Member == member && g.Role == Admin && g.Ended.IsZero() && g.Delegator == "" && w.current(g.Member) {
			return true
		}
	}
	return false
}

func (w workflow) hasAdmin(a Authority, except string) bool {
	for _, g := range w.Team {
		if g.ID != except && g.Role == Admin && g.Authority == a.ID && g.Ended.IsZero() && g.Delegator == "" && w.current(g.Member) {
			return true
		}
	}
	return false
}

func (w workflow) finish(a Authority, state, reason string) {
	a.State, a.Reason, a.Decided, a.Decider = state, reason, w.Now, w.actor
	a.Version++
	w.Authorities[a.ID] = a
	w.event("claim.authority.ended", a.ID, reason, "")
	w.notify(a.Organization, a.ID, reason)
}
