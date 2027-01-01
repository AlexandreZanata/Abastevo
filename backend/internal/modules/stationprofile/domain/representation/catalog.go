package representation

import (
	"time"

	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// A duplicate is asserted by the read-only catalog port. The organization
// may never choose a survivor or turn a shared operator into an authority.
func (w workflow) flagMerges() {
	for station, s := range w.Facts.Stations {
		if s.Survivor == "" || s.Survivor == station {
			continue
		}
		old, _ := w.holder(station)
		target, _ := w.holder(s.Survivor)
		if old.ID == "" || target.ID == "" || sameHolder(old, target) {
			continue
		}
		exists := false
		for _, v := range w.Cases {
			if v.Authority == old.ID && v.FollowUp == target.ID && v.Reason == "MERGE" && (v.State == "OPEN" || v.State == "UNDER_REVIEW") {
				exists = true
			}
		}
		if exists {
			continue
		}
		v := Contest{ID: w.NewID(), Station: station, Authority: old.ID, Opener: "system", Opened: w.Now, Reason: "MERGE", State: "OPEN", FollowUp: target.ID, OriginalReviewer: old.Decider}
		w.Cases[v.ID] = v
		w.event("claim.contest.opened", v.ID, "MERGE", "")
		w.notify("station_reviewer", v.ID, "MERGE")
		w.notify(old.Organization, old.ID, "CONTEST")
		w.notify(target.Organization, target.ID, "CONTEST")
	}
}

func sameHolder(a, b Authority) bool {
	return a.Organization != "" && a.Organization == b.Organization || a.Account != "" && a.Account == b.Account
}

// Preserve existing effective roles without widening a role already held
// on the survivor. Delegations remain tied to the matching administrator.
func (w workflow) carry(old Authority, next *Authority) {
	if !sameHolder(old, *next) || old.Organization == "" {
		return
	}
	roots := map[string]string{}
	for _, temporary := range []bool{false, true} {
		for _, g := range w.Team {
			if (g.Delegator != "") != temporary || !w.active(g, old) {
				continue
			}
			var prior Assignment
			for _, v := range w.Team {
				if v.Member == g.Member && w.active(v, *next) {
					prior = v
					break
				}
			}
			if prior.ID != "" {
				if prior.Role == Admin && prior.Delegator == "" {
					roots[g.ID] = prior.ID
				}
				continue
			}
			if temporary && roots[g.Delegator] == "" {
				continue
			}
			until := g.Until
			if temporary && until.After(next.Until) {
				until = next.Until
			}
			id := w.assign(next, g.Member, g.Role, roots[g.Delegator], until)
			if !temporary && g.Role == Admin {
				roots[g.ID] = id
			}
		}
	}
}

func (w workflow) merge(c Command) (Result, error) {
	s := w.Facts.Stations[c.Station]
	next := w.Facts.Stations[s.Survivor]
	if s.Survivor == "" || s.Survivor == c.Station || !next.Open || next.Survivor != "" || next.Revision == "" {
		return Result{}, ErrConflict
	}
	for _, id := range []string{c.Station, s.Survivor} {
		if err := w.reviewer(id); err != nil {
			return Result{}, err
		}
	}
	snapshot := digest([]string{w.snapshot(c.Station), w.snapshot(s.Survivor)})
	if c.Action == "inspect_merge" {
		return Result{Snapshot: snapshot}, nil
	}
	if c.Seen == "" || c.Seen != snapshot {
		return Result{}, ErrConflict
	}
	old, err := w.holder(c.Station)
	if err != nil {
		return Result{}, err
	}
	keep, err := w.holder(s.Survivor)
	if err != nil {
		return Result{}, err
	}
	if old.ID != "" {
		if old.Operator != next.Operator || old.Operator == "" {
			return Result{}, ErrConflict
		}
		if keep.ID != "" && !sameHolder(old, keep) {
			v := w.Cases[c.Case]
			if v.Reason != "MERGE" || v.Authority != old.ID || v.FollowUp != keep.ID || v.State != "UNDER_REVIEW" || v.Reviewer != w.actor || c.Authority != old.ID && c.Authority != keep.ID {
				return Result{}, ErrConflict
			}
			v.State, v.FollowUp = "UPHELD", c.Authority
			w.Cases[v.ID] = v
			w.event("claim.contest.decided", v.ID, "MERGE", "")
			w.decide(v.ID, "UPHELD", "MERGE", v.FollowUp)
			if c.Authority == old.ID {
				w.finish(keep, "REVOKED", "MERGED")
				keep = Authority{}
			}
		}
		if keep.ID == "" {
			keep = old
			keep.Station, keep.Revision = s.Survivor, next.Revision
			keep.Version++
			keep.Decided, keep.Decider, keep.ReviewNeeded = w.Now, w.actor, false
		} else {
			w.carry(old, &keep)
			w.finish(old, "REVOKED", "MERGED")
		}
		w.Authorities[keep.ID] = keep
		w.event("claim.authority.merged", keep.ID, "MERGED", "")
	}
	for _, x := range w.Claims {
		if x.Station != c.Station || !base.ClaimOpen(x.State) {
			continue
		}
		duplicate := false
		for _, other := range w.Claims {
			if other.Station == s.Survivor && other.Organization == x.Organization && base.ClaimOpen(other.State) {
				duplicate = true
				break
			}
		}
		if duplicate || x.Operator != next.Operator {
			w.change(x, "cancelled", "MERGED")
			continue
		}
		x.Station, x.Revision = s.Survivor, next.Revision
		x.Declaration, x.Proof, x.ProofDigest, x.PowersID = "", "", "", ""
		x.DeclaresUntil, x.Deadline = time.Time{}, time.Time{}
		w.change(x, "draft", "MERGED")
	}
	w.decide(c.Station, "MERGED", "CATALOG", s.Survivor)
	w.expireAssignments()
	return Result{ID: keep.ID, State: keep.State}, nil
}
