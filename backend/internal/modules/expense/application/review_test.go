package application_test

import (
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

func TestDirectExpenseReviewAppliesOnlyCurrentRevision(t *testing.T) {
	author := review.Identity{Accounts: []string{"11111111-1111-4111-8111-111111111111"}}
	reviewer := review.Identity{Accounts: []string{"22222222-2222-4222-8222-222222222222"}}
	facts := review.Facts{Actor: reviewer, Author: author, Permitted: true}
	original := app.Amounts{Category: "TOLL", Payer: "EMPLOYEE", Paid: "1250", Company: "1250"}
	entries := []app.ReviewEntry{{ReviewStatus: app.ReviewStatus{Sequence: 1, Revision: 1, State: review.Submitted}, Kind: review.Submit, Amounts: original}}
	apply := func(kind review.Kind, sequence int64, reason string, correction *app.Amounts, want error) {
		t.Helper()
		entry, err := app.ApplyDecision(entries, facts, app.ReviewInput{Decision: kind, ExpectedSequence: sequence, Reason: reason, Correction: correction})
		if !errors.Is(err, want) {
			t.Fatalf("decision %s: got %v, want %v", kind, err, want)
		}
		if err == nil {
			entries = append(entries, entry)
		}
	}
	apply(review.Approve, 1, "", nil, review.ErrInvalidTransition)
	facts.Actor = author
	apply(review.Open, 1, "", nil, review.ErrSelfApproval)
	facts.Actor = reviewer
	facts.Beneficiary = &reviewer
	apply(review.Open, 1, "", nil, review.ErrSelfApproval)
	facts.Beneficiary = nil
	apply(review.Open, 1, "", nil, nil)
	apply(review.Reject, 2, "", nil, review.ErrReasonRequired)
	apply(review.Return, 2, "", nil, review.ErrReasonRequired)
	apply(review.Return, 2, "Incorrect total", nil, nil)
	corrected := app.Amounts{Category: "PARKING", Payer: "EMPLOYEE", Paid: "1275", Company: "800"}
	apply(review.Resubmit, 3, "", &corrected, review.ErrForbidden)
	facts.Actor = author
	apply(review.Resubmit, 3, "", nil, review.ErrInvalid)
	for _, bad := range []app.Amounts{
		{Category: "FUEL", Payer: "COMPANY", Paid: "1", Company: "1"},
		{Category: "TOLL", Payer: "OTHER", Paid: "1", Company: "1"},
		{Category: "PARKING", Payer: "EMPLOYEE", Paid: "1", Company: "2"},
		{Category: "PARKING", Payer: "EMPLOYEE", Paid: "01", Company: "1"},
		{Category: "TOLL", Payer: "COMPANY", Paid: "1000000000001", Company: "1"},
	} {
		apply(review.Resubmit, 3, "", &bad, review.ErrInvalid)
	}
	apply(review.Resubmit, 3, "", &corrected, nil)
	facts.Actor = reviewer
	apply(review.Open, 4, "", nil, nil)
	apply(review.Approve, 2, "", nil, review.ErrConflict)
	apply(review.Approve, 5, "", &corrected, review.ErrInvalid)
	apply(review.Approve, 5, "", nil, nil)
	apply(review.Return, 6, "late", nil, review.ErrInvalidTransition)
	if entries[0].Amounts != original || entries[2].Reason != "Incorrect total" || entries[5].Amounts != corrected || entries[5].Revision != 2 || entries[5].State != review.Approved {
		t.Fatal("review lost original evidence or approved a stale value")
	}
	entries[1].Paid = "100"
	apply(review.Open, 6, "", nil, app.ErrUnavailable)
}
