package application

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain/payable"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

func TestPayableStateIsDerived(t *testing.T) {
	for want, facts := range map[payable.State]struct {
		owed, paid int64
		cancelled  bool
	}{
		payable.Open: {owed: 154975}, payable.PartiallySettled: {owed: 154975, paid: 100000}, payable.Settled: {owed: 154975, paid: 154975},
		Overpaid: {owed: 145240, paid: 154975}, payable.Cancelled: {cancelled: true},
	} {
		if got := StateOfPayable(facts.owed, facts.paid, facts.cancelled); got != want {
			t.Error(want, got)
		}
	}
	// Nothing owed and nothing paid: there is nothing left to do (B-BR-EMP-825).
	if got := StateOfPayable(0, 0, false); got != payable.Settled {
		t.Error("nothing owed", got)
	}
}

// Every refusal of B-BR-EMP-820..827 has its own answer.
func TestPayableAdmission(t *testing.T) {
	record := func(change func(*PayableInput)) PayableInput {
		in := PayableInput{Kind: PayableRecorded, SupplierID: "s", Document: "NF 4512", DueOn: "2026-12-10", ExpenseIDs: []string{"a", "b"}, Amount: "154975"}
		change(&in)
		return in
	}
	many := make([]string, MaxPayableExpenses+1)
	for i := range many {
		many[i] = strings.Repeat("x", i+1)
	}
	sources := PayableFacts{Supplier: true, Found: 2, Sum: 154975}
	live := PayableFacts{Owed: 154975, Paid: 100000, Revision: 2, FirstDay: "2026-11-03", Today: "2026-12-22",
		Entries: []PayableEntry{{ID: "r", Kind: PayableRecorded}, {ID: "p", Kind: PayablePayment, Amount: "100000"}}}
	undone := live
	undone.Paid, undone.Revision = 0, 3
	undone.Entries = append(slices.Clone(live.Entries), PayableEntry{ID: "q", Kind: PayableReversal, Amount: "100000", ReversedID: "p"})
	over := live
	over.Owed = 99999
	gone := undone
	gone.Cancelled, gone.Owed, gone.Revision = true, 0, 4
	pay := func(change func(*PayableInput)) PayableInput {
		in := PayableInput{Kind: PayablePayment, Revision: 2, Amount: "54975", PaidOn: "2026-12-22", Method: "BANK_SLIP"}
		change(&in)
		return in
	}
	back := PayableInput{Kind: PayableReversal, Revision: 2, ReversedID: "p", Note: "Synthetic"}
	stop := PayableInput{Kind: PayableCancellation, Revision: 3, Note: "Synthetic"}
	with := func(in PayableInput, change func(*PayableInput)) PayableInput { change(&in); return in }
	for name, c := range map[string]struct {
		facts  PayableFacts
		in     PayableInput
		amount int64
		err    error
	}{
		"record":                         {sources, record(func(*PayableInput) {}), 154975, nil},
		"record without number and day":  {sources, record(func(in *PayableInput) { in.Document, in.DueOn = "", "" }), 154975, nil},
		"record of a past due day":       {sources, record(func(in *PayableInput) { in.DueOn = "2025-01-01" }), 154975, nil},
		"unknown supplier":               {PayableFacts{Found: 2, Sum: 154975}, record(func(*PayableInput) {}), 0, review.ErrInvalid},
		"no expense":                     {sources, record(func(in *PayableInput) { in.ExpenseIDs = nil }), 0, review.ErrInvalid},
		"the same expense twice":         {sources, record(func(in *PayableInput) { in.ExpenseIDs = []string{"a", "a"} }), 0, review.ErrInvalid},
		"too many expenses":              {sources, record(func(in *PayableInput) { in.ExpenseIDs = many }), 0, review.ErrInvalid},
		"an expense that costs nothing":  {PayableFacts{Supplier: true, Found: 1, Sum: 154975}, record(func(*PayableInput) {}), 0, review.ErrInvalid},
		"an expense of another payable":  {PayableFacts{Supplier: true, Found: 2, Taken: 1, Sum: 154975}, record(func(*PayableInput) {}), 0, review.ErrConflict},
		"another sum":                    {sources, record(func(in *PayableInput) { in.Amount = "154974" }), 0, review.ErrConflict},
		"a sum that is no amount":        {sources, record(func(in *PayableInput) { in.Amount = "1549.75" }), 0, review.ErrInvalid},
		"a long number":                  {sources, record(func(in *PayableInput) { in.Document = strings.Repeat("9", 61) }), 0, review.ErrInvalid},
		"a number of two lines":          {sources, record(func(in *PayableInput) { in.Document = "1\n2" }), 0, review.ErrInvalid},
		"no such day":                    {sources, record(func(in *PayableInput) { in.DueOn = "2026-02-30" }), 0, review.ErrInvalid},
		"a day of another century":       {sources, record(func(in *PayableInput) { in.DueOn = "2126-01-01" }), 0, review.ErrInvalid},
		"payment of the rest":            {live, pay(func(*PayableInput) {}), 54975, nil},
		"payment on the first day":       {live, pay(func(in *PayableInput) { in.PaidOn = "2026-11-03" }), 54975, nil},
		"payment above the rest":         {live, pay(func(in *PayableInput) { in.Amount = "54976" }), 0, review.ErrInvalid},
		"payment of nothing":             {live, pay(func(in *PayableInput) { in.Amount = "0" }), 0, review.ErrInvalid},
		"payment before the expenses":    {live, pay(func(in *PayableInput) { in.PaidOn = "2026-11-02" }), 0, review.ErrInvalid},
		"payment tomorrow":               {live, pay(func(in *PayableInput) { in.PaidOn = "2026-12-23" }), 0, review.ErrInvalid},
		"payment through the payroll":    {live, pay(func(in *PayableInput) { in.Method = "PAYROLL" }), 0, review.ErrInvalid},
		"payment from an old page":       {live, pay(func(in *PayableInput) { in.Revision = 1 }), 0, review.ErrConflict},
		"payment of an overpaid one":     {over, pay(func(in *PayableInput) { in.Amount = "1" }), 0, review.ErrInvalid},
		"payment of a cancelled one":     {gone, pay(func(in *PayableInput) { in.Revision = 4 }), 0, review.ErrConflict},
		"reversal":                       {live, back, 100000, nil},
		"reversal of an overpaid one":    {over, back, 100000, nil},
		"reversal without a reason":      {live, with(back, func(in *PayableInput) { in.Note = "" }), 0, review.ErrInvalid},
		"reversal of the record":         {live, with(back, func(in *PayableInput) { in.ReversedID = "r" }), 0, ErrNotFound},
		"reversal of an unknown payment": {live, with(back, func(in *PayableInput) { in.ReversedID = "z" }), 0, ErrNotFound},
		"second reversal":                {undone, with(back, func(in *PayableInput) { in.Revision = 3 }), 0, review.ErrConflict},
		"cancellation":                   {undone, stop, 0, nil},
		"cancellation without a reason":  {undone, with(stop, func(in *PayableInput) { in.Note = "" }), 0, review.ErrInvalid},
		"cancellation of a paid one":     {live, with(stop, func(in *PayableInput) { in.Revision = 2 }), 0, review.ErrConflict},
		"second cancellation":            {gone, with(stop, func(in *PayableInput) { in.Revision = 4 }), 0, review.ErrConflict},
		"unknown command":                {live, PayableInput{Kind: "OTHER", Revision: 2}, 0, review.ErrInvalid},
	} {
		if amount, err := c.facts.Admit(c.in); amount != c.amount || !errors.Is(err, c.err) {
			t.Errorf("%s: %d %v", name, amount, err)
		}
	}
}
