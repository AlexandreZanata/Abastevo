package cash

import "testing"

// B-BR-FIS-277. The original sale stays on the books at its face value.
// Only posted customer returns can reduce the obligation.
func TestCustomerReturnPositions(t *testing.T) {
	a := Account{Kind: "SALE", Face: 100, Paid: 40, Unmatched: 1, Revision: 3, Adjustments: 1, Current: 67, CustomerReturns: true}
	if got, err := a.Position(); got != (Position{67, 27, "IN", "PARTIAL"}) || err != nil {
		t.Fatal(got, err)
	}
	pay := Command{Kind: "SETTLE", Method: "PIX", Amount: 28, Digest: another, Revision: 3}
	result(t, a, pay, Event{}, ErrConflict)
	pay.Amount = 27
	result(t, a, pay, Event{Kind: "SETTLE", Method: "PIX", Direction: "IN", Amount: 27, Digest: another}, nil)

	a.Revision, a.Adjustments, a.Current = 4, 2, 33
	if got, err := a.Position(); got != (Position{33, 7, "OUT", "OVERPAID"}) || err != nil {
		t.Fatal(got, err)
	}
	refund := Command{Kind: "REFUND", Method: "PIX", Amount: 8, Digest: another, Revision: 4}
	result(t, a, refund, Event{}, ErrConflict)
	refund.Amount = 7
	event := Event{Kind: "REFUND", Method: "PIX", Direction: "OUT", Amount: 7, Digest: another}
	result(t, a, refund, event, nil)
	a.Paid, a.Revision, a.Unmatched = 33, 5, 2
	result(t, a, Command{Kind: "MATCH", Amount: 7, Direction: "OUT", Digest: another, Original: &event, Revision: 5},
		Event{Kind: "MATCH", Method: "PIX", Direction: "OUT", Amount: 7}, nil)
	result(t, a, Command{Kind: "REVERSE", Original: &event, Revision: 5},
		Event{Kind: "REVERSE", Method: "PIX", Direction: "IN", Amount: 7}, nil)

	a.Revision, a.Adjustments, a.Current = 6, 3, 0
	if got, err := a.Position(); got != (Position{0, 33, "OUT", "OVERPAID"}) || err != nil {
		t.Fatal(got, err)
	}
	a.Paid, a.Revision, a.Unmatched = 0, 7, 3
	if got, err := a.Position(); got != (Position{0, 0, "IN", "CANCELLED"}) || err != nil {
		t.Fatal(got, err)
	}
}

func TestRequireCustomerReturnEvidence(t *testing.T) {
	valid := Account{Kind: "SALE", Face: 1, Current: 1, Revision: 2, Adjustments: 1, CustomerReturns: true}
	// A zero-centavo share still advances the revision.
	if got, err := valid.Position(); got != (Position{1, 1, "IN", "OPEN"}) || err != nil {
		t.Fatal(got, err)
	}
	for _, change := range []func(*Account){
		func(a *Account) { a.CustomerReturns = false },
		func(a *Account) { a.Kind = "SERVICE" },
		func(a *Account) { a.Kind = "PURCHASE" },
		func(a *Account) { a.Current = 2 },
		func(a *Account) { a.Adjustments, a.Current = 0, 0 },
		func(a *Account) { a.Corrected, a.Revision = true, 3 },
		func(a *Account) { a.Paid, a.Unmatched, a.Revision = 2, 1, 3 },
	} {
		a := valid
		change(&a)
		if _, err := a.Position(); err != ErrUnavailable {
			t.Fatal("accepted inconsistent customer return", a, err)
		}
	}
}
