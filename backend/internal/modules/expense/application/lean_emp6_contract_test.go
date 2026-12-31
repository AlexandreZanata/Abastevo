package application

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Money.lean. Days and entries are numbers there.
func TestLeanEmp6ReimbursementEntry(t *testing.T) {
	type in struct {
		Due, Paid, Seen int64
		First, Today    int
		Entries         []struct {
			ID, Of int
			Kind   EntryKind
			Amount int64
		}
		Own          bool
		Amount       *int64
		Day          *int
		Method, Note string
		Reverses     *int
	}
	type out struct {
		Answer string
		Amount int64
	}
	day := func(n int) string { return fmt.Sprintf("2026-11-%02d", n) }
	leancontract.Replay(t, "emp6/reimbursement-entry", func(c in) out {
		facts := ReimbursementFacts{Due: c.Due, Paid: c.Paid, Revision: int64(len(c.Entries)) + 1,
			ReportingDay: day(c.First),
			Today:        day(c.Today), Own: c.Own}
		for _, e := range c.Entries {
			entry := ReimbursementEntry{ID: strconv.Itoa(e.ID), Kind: e.Kind, Amount: strconv.FormatInt(e.Amount, 10)}
			if e.Kind == Reversal {
				entry.ReversedID = strconv.Itoa(e.Of)
			}
			facts.Entries = append(facts.Entries, entry)
		}
		input := PaymentInput{Revision: c.Seen, Method: c.Method, Note: c.Note}
		if c.Amount != nil {
			input.Amount = strconv.FormatInt(*c.Amount, 10)
		}
		if c.Day != nil {
			input.PaidOn = day(*c.Day)
		}
		if c.Reverses != nil {
			input.ReversedID = strconv.Itoa(*c.Reverses)
		}
		kind, amount, err := facts.Admit(input)
		for _, known := range []struct {
			err  error
			code string
		}{
			{nil, string(kind)}, {review.ErrSelfApproval, "SELF_APPROVAL"}, {review.ErrConflict, "CONFLICT"},
			{ErrDayTooEarly, "DAY_TOO_EARLY"}, {ErrDayAfterToday, "DAY_AFTER_TODAY"}, {review.ErrInvalid, "INVALID"},
			{ErrNotFound, "NOT_FOUND"},
		} {
			if errors.Is(err, known.err) {
				return out{Answer: known.code, Amount: amount}
			}
		}
		return out{Answer: err.Error()}
	})
}

func TestLeanEmp6ReimbursementState(t *testing.T) {
	leancontract.Replay(t, "emp6/reimbursement-state", func(c struct{ Due, Paid int64 }) string {
		return string(ReimbursementState(c.Due, c.Paid))
	})
}
