package application

import (
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain/payable"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

func TestReimbursementStateIsDerived(t *testing.T) {
	for _, c := range []struct {
		due, paid int64
		want      payable.State
	}{{3250, 0, payable.Open}, {3250, 1, payable.PartiallySettled}, {3250, 3250, payable.Settled}, {0, 2000, Overpaid}, {0, 0, payable.Settled}} {
		if got := ReimbursementState(c.due, c.paid); got != c.want {
			t.Errorf("due %d paid %d: %s, want %s", c.due, c.paid, got, c.want)
		}
	}
}

// B-BR-EMP-667/668: bounds of a payment and of its reversal.
func TestReimbursementAdmission(t *testing.T) {
	facts := ReimbursementFacts{Due: 3250, Paid: 2000, Revision: 2, ReportingDay: "2026-11-02", Today: "2026-11-20",
		Entries: []ReimbursementEntry{{ID: "a", Kind: Payment, Amount: "2000"}}}
	pay := PaymentInput{Revision: 2, Amount: "1250", PaidOn: "2026-11-20", Method: "PIX"}
	with := func(change func(*PaymentInput)) PaymentInput { in := pay; change(&in); return in }
	back := PaymentInput{Revision: 2, ReversedID: "a", Note: "Paid to another person"}
	reversed := facts
	reversed.Entries = append(reversed.Entries[:1:1], ReimbursementEntry{ID: "b", Kind: Reversal, Amount: "2000", ReversedID: "a"})
	own := facts
	own.Own = true
	for name, c := range map[string]struct {
		facts  ReimbursementFacts
		in     PaymentInput
		kind   EntryKind
		amount int64
		err    error
	}{
		"the exact remaining amount": {facts, pay, Payment, 1250, nil},
		"part of it, first day":      {facts, with(func(p *PaymentInput) { p.Amount, p.PaidOn, p.Note = "1", "2026-11-02", "First half" }), Payment, 1, nil},
		"one centavo too much":       {facts, with(func(p *PaymentInput) { p.Amount = "1251" }), "", 0, review.ErrInvalid},
		"zero":                       {facts, with(func(p *PaymentInput) { p.Amount = "0" }), "", 0, review.ErrInvalid},
		"not canonical":              {facts, with(func(p *PaymentInput) { p.Amount = "01250" }), "", 0, review.ErrInvalid},
		"no amount":                  {facts, with(func(p *PaymentInput) { p.Amount = "" }), "", 0, review.ErrInvalid},
		"before the cost":            {facts, with(func(p *PaymentInput) { p.PaidOn = "2026-11-01" }), "", 0, review.ErrInvalid},
		"tomorrow":                   {facts, with(func(p *PaymentInput) { p.PaidOn = "2026-11-21" }), "", 0, review.ErrInvalid},
		"no such day":                {facts, with(func(p *PaymentInput) { p.PaidOn = "2026-11-31" }), "", 0, review.ErrInvalid},
		"unknown means":              {facts, with(func(p *PaymentInput) { p.Method = "CHEQUE" }), "", 0, review.ErrInvalid},
		"note with two lines":        {facts, with(func(p *PaymentInput) { p.Note = "a\nb" }), "", 0, review.ErrInvalid},
		"note too long":              {facts, with(func(p *PaymentInput) { p.Note = strings.Repeat("ç", 281) }), "", 0, review.ErrInvalid},
		"stale revision":             {facts, with(func(p *PaymentInput) { p.Revision = 1 }), "", 0, review.ErrConflict},
		"own reimbursement":          {own, pay, "", 0, review.ErrSelfApproval},
		"reversal":                   {facts, back, Reversal, 2000, nil},
		"reversal without reason":    {facts, PaymentInput{Revision: 2, ReversedID: "a"}, "", 0, review.ErrInvalid},
		"reversal with an amount":    {facts, PaymentInput{Revision: 2, ReversedID: "a", Note: "x", Amount: "1"}, "", 0, review.ErrInvalid},
		"reversal of nothing":        {facts, PaymentInput{Revision: 2, ReversedID: "z", Note: "x"}, "", 0, ErrNotFound},
		"reversed twice":             {reversed, back, "", 0, review.ErrConflict},
	} {
		kind, amount, err := c.facts.Admit(c.in)
		if kind != c.kind || amount != c.amount || !errors.Is(err, c.err) {
			t.Errorf("%s: %q %d %v, want %q %d %v", name, kind, amount, err, c.kind, c.amount, c.err)
		}
	}
	for _, a := range []ReimbursementAction{ReimbursementRead, ReimbursementWrite, ReimbursementOwn} {
		if p := ReimbursementPolicy(a); p.Permission == "" || p.Fresh != (a == ReimbursementWrite) {
			t.Errorf("policy of %d: %+v", a, p)
		}
	}
	if ReimbursementPolicy(9).Permission != "" {
		t.Error("an unknown action has a permission")
	}
}
