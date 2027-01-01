package domain

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const (
	LegalVerificationRequested LegalState = "VERIFICATION_REQUESTED"
	LegalVerified              LegalState = "VERIFIED"
	LegalRefused               LegalState = "REFUSED"
	LegalLapsed                LegalState = "LAPSED"
)

var ErrVerificationDenied = errors.New("organization: independent review or fresh management required")

// VerificationActor and VerificationEvidence must come from authenticated
// membership, staff and evidence ports. They are not user input. An
// organization membership disqualifies a reviewer of the same company.
type VerificationActor struct {
	Account                 string
	Organization            kernel.OrgID
	Manage, Reviewer, Fresh bool
}

type VerificationEvidence struct {
	privateLegal
	Organization            kernel.OrgID
	Entity, Kind, Reference string
	EntityRevision          int64
	Matches                 bool
}

type VerificationCommand struct {
	Action, Source, Checked, Reason string
	Revision                        int64
	Until                           time.Time
}

// Verification is separate from the declaration. Keep previous revisions
// and the owner notification in the decision transaction. No release table
// or handler accepts these records before the EDR-386 gate is lifted.
type Verification struct {
	privateLegal
	Organization                                 kernel.OrgID
	Entity, Requester, Kind, Reference, Reviewer string
	EntityRevision, Revision                     int64
	State                                        LegalState
	Source, Checked, Reason                      string
	ChangedBy                                    string
	Changed, Decided, Until                      time.Time
	NotifyOwners                                 bool
}

// VerificationSummary is the private, bounded description for the manager.
// A counterparty only receives the result of Current.
type VerificationSummary struct {
	State          LegalState
	Checked        string
	Decided, Until time.Time
}

func (v Verification) Summary(now time.Time) VerificationSummary {
	state := v.State
	if state == "" {
		state = LegalDeclared
	}
	if state == LegalVerified && (now.Before(v.Decided) || !now.Before(v.Until)) {
		state = LegalLapsed
	}
	result := VerificationSummary{State: state}
	if state == LegalVerified {
		result.Checked, result.Decided, result.Until = v.Checked, v.Decided, v.Until
	}
	return result
}

func (v Verification) Current(scope kernel.OrgScope, entity LegalEntity, now time.Time) bool {
	target, err := entity.Snapshot(scope)
	return err == nil && target.State == LegalDeclared && v.Organization == scope.OrgID() && v.Entity == target.ID &&
		v.EntityRevision == target.Revision && v.Revision > 0 && v.Summary(now).State == LegalVerified &&
		!v.Decided.IsZero() && v.Decided.Before(v.Until) && canonicalLegalID(v.Reviewer) && v.Reviewer != v.Requester &&
		canonicalLegalID(v.Requester) && canonicalLegalID(v.Reference) && verificationText(v.Checked) && verificationText(v.Source) && verificationText(v.Kind)
}

func verificationText(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 280 && !strings.ContainsFunc(s, unicode.IsControl)
}

func (v Verification) Apply(scope kernel.OrgScope, entity LegalEntity, actor VerificationActor, p VerificationEvidence, c VerificationCommand, now time.Time) (Verification, error) {
	target, err := entity.Snapshot(scope)
	if err != nil || target.State != LegalDeclared || now.IsZero() || now.Before(v.Changed) {
		return v, ErrInvalid
	}
	if v.Revision != c.Revision || v.Revision < 0 || v.Revision == math.MaxInt64 {
		return v, ErrConflict
	}
	if v.Revision > 0 && (v.Organization != scope.OrgID() || v.Entity != target.ID || v.EntityRevision != target.Revision) {
		return v, ErrConflict
	}
	if !actor.Fresh || !canonicalLegalID(actor.Account) {
		return v, ErrVerificationDenied
	}
	manage := actor.Manage && actor.Organization == scope.OrgID()
	review := actor.Reviewer && actor.Account != v.Requester && actor.Organization != scope.OrgID()
	state := v.Summary(now).State
	evidence := p.Entity == target.ID && p.EntityRevision == target.Revision && p.Organization == scope.OrgID() && canonicalLegalID(p.Reference) && verificationText(p.Kind)
	next := v
	next.Changed, next.ChangedBy, next.Revision = now.UTC(), actor.Account, v.Revision+1
	next.NotifyOwners = false
	switch c.Action {
	case "REQUEST":
		if !manage {
			return v, ErrVerificationDenied
		}
		if state != LegalDeclared && state != LegalLapsed && state != LegalRefused {
			return v, ErrTransition
		}
		if !evidence {
			return v, ErrInvalid
		}
		next.Organization, next.Entity, next.EntityRevision = scope.OrgID(), target.ID, target.Revision
		next.State, next.Requester, next.Kind, next.Reference = LegalVerificationRequested, actor.Account, p.Kind, p.Reference
		next.Reviewer, next.Source, next.Checked, next.Reason = "", "", "", ""
		next.Decided, next.Until = time.Time{}, time.Time{}
	case "CANCEL":
		if !manage {
			return v, ErrVerificationDenied
		}
		if state != LegalVerificationRequested {
			return v, ErrTransition
		}
		next.State = LegalDeclared
	case "REFUSE", "VERIFY":
		if !review {
			return v, ErrVerificationDenied
		}
		if state != LegalVerificationRequested {
			return v, ErrTransition
		}
		next.Reviewer, next.Decided, next.NotifyOwners = actor.Account, now.UTC(), true
		if c.Action == "REFUSE" {
			if !verificationText(c.Reason) {
				return v, ErrInvalid
			}
			next.State, next.Reason = LegalRefused, c.Reason
			break
		}
		if !evidence || p.Reference != v.Reference || p.Kind != v.Kind || !p.Matches || !verificationText(c.Source) || !verificationText(c.Checked) {
			return v, ErrInvalid
		}
		if c.Until.IsZero() {
			c.Until = now.UTC().AddDate(1, 0, 0)
		}
		if !c.Until.After(now) {
			return v, ErrInvalid
		}
		next.State, next.Source, next.Checked, next.Until = LegalVerified, c.Source, c.Checked, c.Until.UTC()
	case "REVOKE":
		if !review && !manage {
			return v, ErrVerificationDenied
		}
		if state != LegalVerified && state != LegalDeclared && state != LegalLapsed && state != LegalRefused {
			return v, ErrTransition
		}
		if !verificationText(c.Reason) {
			return v, ErrInvalid
		}
		next.Organization, next.Entity, next.EntityRevision = scope.OrgID(), target.ID, target.Revision
		next.State, next.Reason, next.NotifyOwners = LegalRevoked, c.Reason, true
	default:
		return v, ErrInvalid
	}
	return next, nil
}
