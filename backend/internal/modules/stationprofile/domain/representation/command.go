package representation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	base "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

type workflow struct {
	*Records
	Run
	member Member
	actor  string
}

func digest(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func bounded(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 500 && !strings.ContainsFunc(s, unicode.IsControl)
}

func (r Records) clone() Records {
	r.Claims = maps.Clone(r.Claims)
	r.Team = maps.Clone(r.Team)
	r.Cases = maps.Clone(r.Cases)
	r.Authorities = maps.Clone(r.Authorities)
	r.Operations = maps.Clone(r.Operations)
	r.Audit = slices.Clone(r.Audit)
	r.Decisions = slices.Clone(r.Decisions)
	r.Notices = slices.Clone(r.Notices)
	return r
}

// Apply operates on a locked working copy. Failed commands cannot leave a
// partial decision, grant, assignment, notification or idempotency receipt.
func (r *Records) Apply(run Run, c Command) (Result, error) {
	if r == nil || r.Claims == nil || r.Authorities == nil || r.Team == nil || r.Cases == nil || r.Operations == nil || run.NewID == nil || run.Now.IsZero() {
		return Result{}, ErrInvalid
	}
	next := r.clone()
	w := workflow{Records: &next, Run: run, actor: run.By.Account}
	by := run.By
	if by.Scheduler {
		if by.Account != "" || by.Membership != "" || (c.Action != "check" && c.Action != "sweep") {
			return Result{}, ErrDenied
		}
		w.actor = "system"
	} else if c.Action != "badge" {
		if by.Account == "" || !run.Facts.Accounts[by.Account] {
			return Result{}, ErrDenied
		}
		if by.Membership != "" {
			w.member = run.Facts.Members[by.Membership]
			if !w.member.Active || w.member.Account != by.Account || run.Facts.Organizations[w.member.Organization].Status != "ACTIVE" {
				return Result{}, ErrDenied
			}
		}
		if !by.Fresh && c.Action != "status" && c.Action != "authority_status" && c.Action != "use" && c.Action != "contest" {
			return Result{}, ErrFresh
		}
	}
	// A receipt records a past operation, not a durable capability.
	switch c.Action {
	case "inspect", "inspect_merge", "merge", "approve", "deny", "request_info", "take", "dismiss", "uphold", "suspend", "revoke", "restore":
		if !w.Facts.Reviewers[w.actor] {
			return Result{}, ErrDenied
		}
	case "open":
		live, err := w.holder(c.Station)
		if err != nil {
			return Result{}, err
		}
		if !w.member.CanSubmit && !(c.Kind == Renewal && w.isAdmin(live, w.By.Membership)) {
			return Result{}, ErrDenied
		}
	case "declare", "upload", "answer", "cancel", "status":
		x, ok := w.Claims[c.Claim]
		if !ok || !w.canSubmit(x, w.By.Membership) {
			return Result{}, ErrDenied
		}
	}
	read := c.Action == "authority_status" || c.Action == "inspect_merge" || c.Action == "badge" || c.Action == "status" || c.Action == "inspect" || c.Action == "use"
	var hash string
	if !read {
		if c.Operation == "" {
			return Result{}, ErrInvalid
		}
		hash = digest([]any{by, c})
		if hash == "" {
			return Result{}, ErrInvalid
		}
		if previous, ok := next.Operations[c.Operation]; ok {
			if hash != previous.Digest {
				return Result{}, ErrReused
			}
			v := previous.Result
			v.Replayed = true
			return v, nil
		}
	}
	w.advance()
	result, err := w.dispatch(c)
	if err != nil {
		return Result{}, err
	}
	if !read {
		next.Operations[c.Operation] = Receipt{Digest: hash, Result: result}
	}
	*r = next
	return result, nil
}

func (w workflow) dispatch(c Command) (Result, error) {
	switch c.Action {
	case "open":
		return w.open(c)
	case "declare", "upload", "check", "answer", "cancel", "status":
		return w.progress(c)
	case "inspect", "approve", "deny", "request_info":
		return w.review(c)
	default:
		return w.other(c)
	}
}

func (w workflow) event(action, target, reason, delegation string) {
	w.Audit = append(w.Audit, Event{Action: action, Actor: w.actor, Target: target, Reason: reason, Delegation: delegation, At: w.Now})
}

func (w workflow) decide(target, action, reason, ref string) {
	w.Decisions = append(w.Decisions, Decision{Target: target, Actor: w.actor, Action: action, Reason: reason, Reference: ref, At: w.Now})
}

func (w workflow) notify(to, id, category string) {
	if to != "" {
		w.Notices = append(w.Notices, Notice{Audience: to, Target: id, Category: category, At: w.Now})
	}
}

func (w workflow) change(x Claim, state, reason string) {
	x.State = state
	x.Progress = w.Now
	x.Reason = reason
	if !base.ClaimOpen(state) {
		x.Decided = w.Now
		x.Deadline = time.Time{}
	}
	w.Claims[x.ID] = x
	w.event("claim.claim."+state, x.ID, reason, "")
	w.notify(x.Account, x.ID, state)
}

func (w workflow) current(id string) bool {
	m, ok := w.Facts.Members[id]
	return ok && m.Active && w.Facts.Accounts[m.Account]
}

func (w workflow) reviewer(station string) error {
	if !w.Facts.Reviewers[w.actor] || w.By.Scheduler {
		return ErrDenied
	}
	conflicted := func(org, account string) bool {
		if w.actor == account {
			return true
		}
		for _, m := range w.Facts.Members {
			if m.Account == w.actor && m.Organization == org && m.Active {
				return true
			}
		}
		return false
	}
	for _, claim := range w.Claims {
		if claim.Station == station && base.ClaimOpen(claim.State) && conflicted(claim.Organization, claim.Account) {
			return ErrSelf
		}
	}
	for _, a := range w.Authorities {
		if a.Station == station && a.live() && conflicted(a.Organization, a.Account) {
			return ErrSelf
		}
	}
	for _, v := range w.Cases {
		if v.Station == station && v.Opener == w.actor && (v.State == "OPEN" || v.State == "UNDER_REVIEW") {
			return ErrSelf
		}
	}
	return nil
}

func (a Authority) live() bool { return a.State == "ACTIVE" || a.State == "SUSPENDED" }
func (w workflow) holder(station string) (Authority, error) {
	var found Authority
	for _, a := range w.Authorities {
		if a.Station == station && a.live() {
			if found.ID != "" {
				return Authority{}, ErrConflict
			}
			found = a
		}
	}
	return found, nil
}
