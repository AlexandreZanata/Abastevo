package domain

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-BO-33 and 35: contracts/lean/Abastevo/Rules/BackofficeReview.lean.
func TestLeanBackofficeClaimDecision(t *testing.T) {
	type in struct {
		Decision, State, Requested, Registered     string
		Identity, Authority, Registry, Own, Active bool
		Documents                                  int
	}
	names := []struct {
		err  error
		name string
	}{
		{ErrReviewInput, "input"}, {ErrReviewClosed, "closed"}, {ErrReviewOwn, "own"}, {ErrReviewChecks, "checks"},
		{ErrReviewAccount, "account"}, {ErrReviewDocument, "document"}, {ErrReviewRegistry, "registry"},
	}
	leancontract.Replay(t, "backoffice/claim-decision", func(c in) string {
		err := CheckReview(c.Decision, ReviewChecks{c.Identity, c.Authority, c.Registry}, ReviewFacts{
			State: c.State, UsableDocuments: c.Documents, AccountActive: c.Active, OwnRequest: c.Own,
			RequestedCNPJ: c.Requested, RegisteredCNPJ: c.Registered,
		})
		if err == nil {
			return "accepted"
		}
		for _, known := range names {
			if errors.Is(err, known.err) {
				return known.name
			}
		}
		return err.Error()
	})
}

// B-BR-BO-36.
func TestLeanBackofficeRepresentation(t *testing.T) {
	type in struct{ From, Change string }
	leancontract.Replay(t, "backoffice/representation", func(c in) string {
		next, err := NextGrantStatus(c.From, c.Change)
		if (err == nil) != (next != "") {
			t.Errorf("%s %s: %q with %v", c.From, c.Change, next, err)
		}
		return next
	})
}

// B-BR-BO-38 writes six documents for one account. The other tests of the limit use the constant,
// so a changed number would pass there.
func TestLeanBackofficeWrittenDocumentLimit(t *testing.T) {
	if MaxLiveProofs != 6 {
		t.Errorf("one account keeps %d documents, and the document says 6", MaxLiveProofs)
	}
}
