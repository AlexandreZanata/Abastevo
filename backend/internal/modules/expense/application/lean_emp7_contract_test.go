package application_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Approval.lean.
func TestLeanContractEmp7ApproveLess(t *testing.T) {
	type in struct {
		Company, Approved string
		Decision          review.Kind
		Reason            bool
	}
	type out struct{ Answer, Approved string }
	facts := review.Facts{Actor: review.Identity{Accounts: []string{id(2)}}, Author: review.Identity{Accounts: []string{id(1)}}, Permitted: true}
	leancontract.Replay(t, "emp7/approve-less", func(c in) out {
		// The company bears a part of what was paid, so the total never answers for the share.
		amounts := app.Amounts{Category: "TOLL", Payer: "EMPLOYEE", Paid: "5000", Company: c.Company}
		history := []app.ReviewEntry{
			{ReviewStatus: app.ReviewStatus{Sequence: 1, Revision: 1, State: review.Submitted}, Kind: review.Submit, Amounts: amounts},
			{ReviewStatus: app.ReviewStatus{Sequence: 2, Revision: 1, State: review.InReview}, Kind: review.Open, Amounts: amounts},
		}
		input := app.ReviewInput{Decision: c.Decision, ExpectedSequence: 2, Approved: c.Approved}
		if c.Reason {
			input.Reason = "synthetic"
		}
		entry, err := app.ApplyDecision(history, facts, input)
		switch {
		case errors.Is(err, review.ErrReasonRequired):
			return out{Answer: "REASON_REQUIRED"}
		case errors.Is(err, review.ErrInvalid):
			return out{Answer: "INVALID"}
		case err != nil:
			t.Fatal(err)
		}
		if entry.Amounts != amounts {
			t.Errorf("%+v changed what was submitted: %+v", c, entry.Amounts)
		}
		if _, err := app.ReplayReview(append(history, entry)); err != nil {
			t.Errorf("%+v is not read back: %v", c, err)
		}
		return out{Answer: "ACCEPTED", Approved: entry.Approved}
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp7Advance.lean: day 1 is
// 2000-01-01, a note is its number of letters, and today is day 20.
func TestLeanContractEmp7AdvanceEntry(t *testing.T) {
	type in struct {
		Given, Open int64
		GivenOn     int `json:"given_on"`
		Entries     []struct {
			ID, Undoes int
			Kind, Part app.AdvanceKind
			Amount     int64
		}
		Request struct {
			Kind              app.AdvanceKind
			Seen              int64
			Own, Active, Cost bool
			Amount, Method    string
			Note, Undoes      int
			Day               *int
		}
	}
	type out struct {
		Answer string
		Amount int64
	}
	day := func(n int) string { return time.Date(1999, 12, 31+n, 0, 0, 0, 0, time.UTC).Format(time.DateOnly) }
	leancontract.Replay(t, "emp7/advance-entry", func(c in) out {
		r := c.Request
		facts := app.AdvanceFacts{Given: c.Given, Open: c.Open, Revision: int64(len(c.Entries)), GivenOn: day(c.GivenOn), Today: day(20), Own: r.Own, Active: r.Active}
		for _, e := range c.Entries {
			entry := app.AdvanceEntry{ID: strconv.Itoa(e.ID), Kind: e.Kind, Part: e.Part, Amount: strconv.FormatInt(e.Amount, 10)}
			if e.Undoes != 0 {
				entry.ReversedID = strconv.Itoa(e.Undoes)
			}
			facts.Entries = append(facts.Entries, entry)
		}
		input := app.AdvanceInput{Kind: r.Kind, Revision: r.Seen, Amount: r.Amount, Method: r.Method, Note: strings.Repeat("a", r.Note), ReversedID: strconv.Itoa(r.Undoes), Day: "2000-02-30"}
		if r.Day != nil {
			input.Day = day(*r.Day)
		}
		if r.Cost {
			input.ExpenseID = id(5)
		}
		amount, err := facts.Admit(input)
		// The two days are also an invalid entry, so they are asked first.
		for _, known := range []struct {
			err  error
			code string
		}{{app.ErrDayAfterToday, "DAY_AFTER_TODAY"}, {app.ErrDayTooEarly, "DAY_TOO_EARLY"}, {review.ErrSelfApproval, "SELF_APPROVAL"}, {review.ErrConflict, "CONFLICT"},
			{review.ErrInvalid, "INVALID"}, {app.ErrNotFound, "NOT_FOUND"}} {
			if errors.Is(err, known.err) {
				return out{Answer: known.code, Amount: amount}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		return out{Answer: "ADMITTED", Amount: amount}
	})
}

func TestLeanContractEmp7AdvanceState(t *testing.T) {
	leancontract.Replay(t, "emp7/advance-state", func(c struct{ Given, Open int64 }) app.AdvanceState { return app.StateOfAdvance(c.Given, c.Open) })
}
