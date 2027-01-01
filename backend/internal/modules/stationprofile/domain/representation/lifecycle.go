package representation

import (
	"slices"

	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// advance is also run on reads. A missed job can never extend a grant.
// Time and membership changes are attributed to the system, not the reader.
func (w workflow) advance() {
	w.actor = "system"
	for _, x := range w.Claims {
		if !base.ClaimOpen(x.State) {
			continue
		}
		m := w.Facts.Members[x.Member]
		switch {
		case !w.current(x.Member) || m.Account != x.Account || m.Organization != x.Organization:
			w.change(x, "cancelled", "MEMBERSHIP_ENDED")
		case !x.Deadline.IsZero() && !w.Now.Before(x.Deadline):
			w.change(x, "expired", "NO_RESPONSE")
		case (x.State == "draft" || x.State == "awaiting_proof" || x.State == "needs_information") && !w.Now.Before(x.Progress.AddDate(0, 0, 30)):
			w.change(x, "expired", "NO_PROGRESS")
		}
	}
	for _, a := range w.Authorities {
		if !a.live() {
			continue
		}
		station := w.Facts.Stations[a.Station]
		entity := w.Facts.Entities[a.Entity]
		switch {
		case !w.Now.Before(a.Until) && (a.Account == "" || !a.Until.IsZero()):
			w.finish(a, "EXPIRED", "VALIDITY")
			continue
		case a.Account != "" && !w.Facts.Accounts[a.Account] || w.Facts.Organizations[a.Organization].Status == "CLOSED":
			w.finish(a, "REVOKED", "HOLDER_CLOSED")
			continue
		}
		if a.Account != "" {
			continue
		}
		if a.State == "ACTIVE" {
			if !w.applicable(a) {
				if !a.ReviewNeeded {
					a.ReviewNeeded = true
					w.event("claim.authority.review_required", a.ID, "INAPPLICABLE", "")
					w.notify(a.Organization, a.ID, "MATCH_REQUIRED")
					w.notify("station_reviewer", a.ID, "REVIEW_REQUIRED")
				}
			} else {
				a.ReviewNeeded = false
			}
		}
		if !station.Open && !station.ClosedAt.IsZero() && !w.Now.Before(station.ClosedAt.AddDate(0, 0, 90)) ||
			!entity.Verified && !entity.UnverifiedAt.IsZero() && !w.Now.Before(entity.UnverifiedAt.AddDate(0, 0, 30)) {
			// The timer escalates a case; revocation for this reason requires
			// an independent reviewer. Only expiry and holder closure are automatic.
			if a.Reason != "REVIEW_DUE" && a.State == "ACTIVE" {
				a.Reason = "REVIEW_DUE"
				w.notify("station_reviewer", a.ID, "REVIEW_DUE")
			}
		}
		for bit, days := range []int{60, 30, 7} {
			if a.Reminders&(1<<bit) == 0 && !w.Now.Before(a.Until.AddDate(0, 0, -days)) {
				a.Reminders |= 1 << bit
				w.notify(a.Organization, a.ID, []string{"RENEW_60", "RENEW_30", "RENEW_7"}[bit])
			}
		}
		w.Authorities[a.ID] = a
	}
	w.expireAssignments()
	w.flagMerges()
}

func (w workflow) other(c Command) (Result, error) {
	switch c.Action {
	case "merge", "inspect_merge":
		return w.merge(c)
	case "sweep":
		if !w.By.Scheduler {
			return Result{}, ErrDenied
		}
		return Result{State: "CHECKED"}, nil
	case "authority_status":
		return w.status(w.Authorities[c.Authority])
	case "badge":
		a, err := w.holder(c.Station)
		if err != nil {
			return Result{}, err
		}
		return Result{Allowed: w.applicable(a)}, nil
	case "contest", "take", "dismiss", "uphold", "withdraw":
		return w.contest(c)
	case "suspend", "restore", "revoke", "relinquish", "consent":
		return w.authority(c)
	case "assign", "end", "use":
		return w.team(c)
	default:
		return Result{}, ErrInvalid
	}
}

func (w workflow) contest(c Command) (Result, error) {
	if c.Action == "contest" {
		v := Contest{ID: w.NewID(), Opener: w.actor, Opened: w.Now, State: "OPEN", Reason: c.Reason}
		switch {
		case c.Claim != "" && c.Authority == "":
			x := w.Claims[c.Claim]
			if x.Organization == "" || !w.member.CanSubmit || w.member.Organization != x.Organization {
				return Result{}, ErrDenied
			}
			if !w.By.Fresh {
				return Result{}, ErrFresh
			}
			if x.State != "denied" || c.Reason != "APPEAL" || !w.Now.Before(x.Decided.AddDate(0, 0, 30)) {
				return Result{}, ErrConflict
			}
			v.Claim, v.Station, v.OriginalReviewer = x.ID, x.Station, x.Decider
		case c.Authority != "" && c.Claim == "":
			a := w.Authorities[c.Authority]
			if a.ID == "" {
				return Result{}, ErrMissing
			}
			switch c.Reason {
			case "APPEAL":
				if !w.canActFor(a) || !w.By.Fresh {
					return Result{}, ErrDenied
				}
				if a.State != "SUSPENDED" && a.State != "REVOKED" || !w.Now.Before(a.Decided.AddDate(0, 0, 30)) {
					return Result{}, ErrConflict
				}
			case "IMPERSONATION":
				if !a.live() {
					return Result{}, ErrConflict
				}
			case "TRANSFER":
				x := w.Claims[c.Linked]
				if x.Kind != Transfer || x.Authority != a.ID || x.Account != w.actor || !w.By.Fresh || !base.ClaimOpen(x.State) {
					return Result{}, ErrDenied
				}
				v.FollowUp = x.ID
			default:
				return Result{}, ErrInvalid
			}
			v.AuthorityVersion = a.Version
			v.Authority, v.Station, v.OriginalReviewer = a.ID, a.Station, a.Decider
		default:
			return Result{}, ErrInvalid
		}
		for _, previous := range w.Cases {
			if previous.Claim != v.Claim || previous.Authority != v.Authority || previous.AuthorityVersion != v.AuthorityVersion {
				continue
			}
			if previous.Reason == "APPEAL" && v.Reason == "APPEAL" || previous.Opener == w.actor && (previous.State == "OPEN" || previous.State == "UNDER_REVIEW") {
				return Result{}, ErrDuplicate
			}
		}
		w.Cases[v.ID] = v
		w.event("claim.contest.opened", v.ID, c.Reason, "")
		w.notify("station_reviewer", v.ID, "CONTEST")
		if v.Authority != "" {
			w.notify(w.Authorities[v.Authority].Organization, v.Authority, "CONTEST")
		}
		return Result{ID: v.ID, State: v.State}, nil
	}
	v := w.Cases[c.Case]
	if v.ID == "" {
		return Result{}, ErrMissing
	}
	if v.Reason == "MERGE" && c.Action != "take" {
		return Result{}, ErrConflict
	}
	if c.Action == "withdraw" {
		if v.State != "OPEN" || v.Opener != w.actor {
			return Result{}, ErrDenied
		}
		v.State = "DISMISSED"
		c.Reason = "WITHDRAWN"
	} else {
		if err := w.reviewer(v.Station); err != nil {
			return Result{}, err
		}
		if v.OriginalReviewer == w.actor || v.Opener == w.actor {
			return Result{}, ErrSelf
		}
		for _, m := range w.Facts.Members {
			if m.Account == w.actor && m.Active && (m.Organization == w.Claims[v.Claim].Organization || m.Organization == w.Authorities[v.Authority].Organization) {
				return Result{}, ErrSelf
			}
		}
		if c.Action == "take" {
			if v.State != "OPEN" {
				return Result{}, ErrConflict
			}
			v.Reviewer, v.State = w.actor, "UNDER_REVIEW"
			w.Cases[v.ID] = v
			w.event("claim.contest.taken", v.ID, v.Reason, "")
			return Result{ID: v.ID, State: v.State}, nil
		}
		if v.State != "UNDER_REVIEW" || v.Reviewer != w.actor {
			return Result{}, ErrConflict
		}
		if !slices.Contains([]string{"EVIDENCE", "IDENTITY", "OPERATOR", "POWERS"}, c.Reason) {
			return Result{}, ErrInvalid
		}
		v.State = "DISMISSED"
		if c.Action == "uphold" {
			v.State = "UPHELD"
			if err := w.followUp(&v); err != nil {
				return Result{}, err
			}
		}
		w.decide(v.ID, v.State, c.Reason, v.FollowUp)
	}
	w.Cases[v.ID] = v
	w.event("claim.contest.decided", v.ID, c.Reason, "")
	w.notify(v.Opener, v.ID, v.State)
	return Result{ID: v.ID, State: v.State}, nil
}

func (w workflow) followUp(v *Contest) error {
	switch {
	case v.Claim != "":
		x := w.Claims[v.Claim]
		if x.State != "denied" {
			return ErrConflict
		}
		x.UpheldCase = v.ID
		w.Claims[x.ID] = x
		return w.followUpDraft(v, x)
	case v.Reason == "TRANSFER":
		x := w.Claims[v.FollowUp]
		if x.Authority != v.Authority || x.Account != v.Opener || !base.ClaimOpen(x.State) {
			return ErrConflict
		}
		x.UpheldCase = v.ID
		x.ConsentRevision = w.Authorities[v.Authority].Version
		w.Claims[x.ID] = x
	case v.Reason == "IMPERSONATION":
		a := w.Authorities[v.Authority]
		if !a.live() {
			return ErrConflict
		}
		w.finish(a, "REVOKED", "IMPERSONATION")
		v.FollowUp = a.ID
		w.decide(a.ID, "REVOKED", "IMPERSONATION", v.ID)
	default:
		a := w.Authorities[v.Authority]
		if a.Version != v.AuthorityVersion {
			return ErrConflict
		}
		if a.State == "REVOKED" {
			return w.followUpDraft(v, w.Claims[a.Claim])
		}
		if a.State != "SUSPENDED" {
			return ErrConflict
		}
		if _, err := w.authority(Command{Action: "restore", Reason: "EVIDENCE", Authority: a.ID, Version: a.Version}); err != nil {
			return err
		}
		v.FollowUp = a.ID
	}
	return nil
}

func (w workflow) canActFor(a Authority) bool {
	return a.Account != "" && a.Account == w.actor || a.Organization != "" && w.member.CanSubmit && a.Organization == w.member.Organization
}

func (w workflow) followUpDraft(v *Contest, x Claim) error {
	// An upheld appeal opens a new draft. The denial, declaration and
	// evidence retention clock belong to the old claim and never change.
	if !w.canSubmit(x, x.Member) || w.Facts.Members[x.Member].Account != x.Account || w.Facts.Organizations[x.Organization].Status != "ACTIVE" {
		return ErrConflict
	}
	holder, err := w.holder(x.Station)
	if err != nil {
		return err
	}
	kind := Initial
	if holder.ID != "" {
		kind = Transfer
	}
	draft, err := w.openFor(Command{Station: x.Station, Entity: x.Entity, Kind: kind, Linked: x.ID, Relation: x.Relation, Employee: x.Employee}, x.Member)
	if err != nil {
		return err
	}
	v.FollowUp = draft.ID
	w.notify(x.Account, draft.ID, "NEW_LINKED_CLAIM")
	return nil
}
