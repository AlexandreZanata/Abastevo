package application_test

import (
	"encoding/json"
	"errors"
	"strings"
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

// B-BR-EMP-750: an approval may accept less than the submitted company share,
// in whole centavos, with a reason. Everything else is refused before a write.
func TestApprovalOfALowerCompanyAmount(t *testing.T) {
	facts := review.Facts{Actor: review.Identity{Accounts: []string{"22222222-2222-4222-8222-222222222222"}},
		Author: review.Identity{Accounts: []string{"11111111-1111-4111-8111-111111111111"}}, Permitted: true}
	opened := func(company string) []app.ReviewEntry {
		amounts := app.Amounts{Category: "TOLL", Payer: "EMPLOYEE", Paid: "74200", Company: company}
		return []app.ReviewEntry{
			{ReviewStatus: app.ReviewStatus{Sequence: 1, Revision: 1, State: review.Submitted}, Kind: review.Submit, Amounts: amounts},
			{ReviewStatus: app.ReviewStatus{Sequence: 2, Revision: 1, State: review.InReview}, Kind: review.Open, Amounts: amounts},
		}
	}
	const why = "Two hours were private"
	for name, test := range map[string]struct {
		kind                      review.Kind
		company, approved, reason string
		want                      error
		stored                    string
	}{
		"in full without an amount":   {review.Approve, "74200", "", "", nil, ""},
		"in full by its amount":       {review.Approve, "74200", "74200", "", nil, ""},
		"part":                        {review.Approve, "74200", "70000", why, nil, "70000"},
		"one centavo less":            {review.Approve, "74200", "74199", why, nil, "74199"},
		"one centavo":                 {review.Approve, "74200", "1", why, nil, "1"},
		"the share, not the total":    {review.Approve, "50000", "50001", why, review.ErrInvalid, ""},
		"above the share":             {review.Approve, "74200", "74201", why, review.ErrInvalid, ""},
		"nothing":                     {review.Approve, "74200", "0", why, review.ErrInvalid, ""},
		"nothing of nothing":          {review.Approve, "0", "0", why, review.ErrInvalid, ""},
		"negative":                    {review.Approve, "74200", "-1", why, review.ErrInvalid, ""},
		"another spelling":            {review.Approve, "74200", "070000", why, review.ErrInvalid, ""},
		"a fraction of a centavo":     {review.Approve, "74200", "70000.5", why, review.ErrInvalid, ""},
		"an exponent":                 {review.Approve, "74200", "7e4", why, review.ErrInvalid, ""},
		"above the largest amount":    {review.Approve, "74200", "99999999999999999999", why, review.ErrInvalid, ""},
		"less without a reason":       {review.Approve, "74200", "70000", "", review.ErrReasonRequired, ""},
		"an amount on a return":       {review.Return, "74200", "70000", why, review.ErrInvalid, ""},
		"an amount on a rejection":    {review.Reject, "74200", "70000", why, review.ErrInvalid, ""},
		"the full amount on a return": {review.Return, "74200", "74200", why, review.ErrInvalid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			history := opened(test.company)
			entry, err := app.ApplyDecision(history, facts, app.ReviewInput{Decision: test.kind, ExpectedSequence: 2, Reason: test.reason, Approved: test.approved})
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			if err != nil {
				return
			}
			if entry.Approved != test.stored || entry.Amounts != history[0].Amounts {
				t.Fatal("approved amount or submitted values", entry.Approved, entry.Amounts)
			}
			if _, err := app.ReplayReview(append(history, entry)); err != nil {
				t.Fatal("the stored approval does not replay", err)
			}
		})
	}
	if _, err := app.ApplyDecision(opened("74200")[:1], facts, app.ReviewInput{Decision: review.Open, ExpectedSequence: 1, Approved: "70000"}); !errors.Is(err, review.ErrInvalid) {
		t.Fatal("an opening carried an amount", err)
	}
	// What is stored is judged again on each read.
	for name, change := range map[string]func(*app.ReviewEntry){
		"nothing":             func(e *app.ReviewEntry) { e.Approved = "0" },
		"the whole share":     func(e *app.ReviewEntry) { e.Approved = "74200" },
		"above the share":     func(e *app.ReviewEntry) { e.Approved = "74201" },
		"without a reason":    func(e *app.ReviewEntry) { e.Reason = "" },
		"on another decision": func(e *app.ReviewEntry) { e.Kind, e.State = review.Return, review.Returned },
		"a changed share":     func(e *app.ReviewEntry) { e.Company = "70000" },
	} {
		entry := app.ReviewEntry{ReviewStatus: app.ReviewStatus{Sequence: 3, Revision: 1, State: review.Approved}, Kind: review.Approve, Reason: why, Amounts: opened("74200")[0].Amounts, Approved: "70000"}
		change(&entry)
		if _, err := app.ReplayReview(append(opened("74200"), entry)); !errors.Is(err, app.ErrUnavailable) {
			t.Fatal("an impossible approval was read:", name, err)
		}
	}
}

// An operation sent before the upgrade is retried after it: the same request
// keeps the same digest while it names no amount.
func TestApprovalWithoutAnAmountKeepsItsRequestDigest(t *testing.T) {
	raw, err := json.Marshal(app.ReviewInput{ExpectedSequence: 2, Decision: review.Approve})
	if err != nil || string(raw) != `{"ExpectedSequence":2,"Decision":"APPROVE","Reason":"","Correction":null}` {
		t.Fatal("request digest input", string(raw), err)
	}
	if raw, err = json.Marshal(app.ReviewInput{ExpectedSequence: 2, Decision: review.Approve, Reason: "r", Approved: "1"}); err != nil || !strings.Contains(string(raw), `"Approved":"1"`) {
		t.Fatal("the amount is outside the digest", string(raw), err)
	}
}
