package domain_test

import (
	"errors"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessReview.lean. It numbers the
// identifiers of a person; the test spreads them over the three kinds.
func TestLeanAccessReview(t *testing.T) {
	type in struct {
		Path                       []review.Kind
		Kind                       review.Kind
		Revision                   int64
		Actor, Author, Beneficiary []int64
		Permitted                  bool
	}
	type out struct {
		Error    string
		State    review.State
		Revision int64
	}
	person := func(ids []int64) review.Identity {
		var p review.Identity
		for _, id := range ids {
			switch id % 3 {
			case 0:
				p.Accounts = append(p.Accounts, uuid(id))
			case 1:
				p.Memberships = append(p.Memberships, uuid(id))
			default:
				p.Employees = append(p.Employees, uuid(id))
			}
		}
		return p
	}
	reason := func(kind review.Kind) string {
		if kind.ReasonPolicy() == review.ReasonRequired {
			return "synthetic reason"
		}
		return ""
	}
	codes := map[error]string{review.ErrInvalid: "INVALID", review.ErrForbidden: "FORBIDDEN", review.ErrSelfApproval: "SELF_APPROVAL",
		review.ErrConflict: "CONFLICT", review.ErrInvalidTransition: "INVALID_TRANSITION"}
	leancontract.Replay(t, "access/review", func(c in) out {
		current := review.NewDraft()
		for _, kind := range c.Path {
			current = apply(t, current, kind, reason(kind))
		}
		facts := review.Facts{Actor: person(c.Actor), Author: person(c.Author), Permitted: c.Permitted}
		if len(c.Beneficiary) > 0 {
			beneficiary := person(c.Beneficiary)
			facts.Beneficiary = &beneficiary
		}
		next, err := current.Apply(review.Command{Kind: c.Kind, Revision: c.Revision, Reason: reason(c.Kind)}, facts)
		for known, code := range codes {
			if errors.Is(err, known) {
				return out{Error: code}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		return out{State: next.State(), Revision: next.Revision()}
	})
}
