package cash

import "testing"

// B-BR-FIS-131. A purchase correction moves the amount owed without
// touching money already recorded as paid.
func TestAdjustedPurchasePositions(t *testing.T) {
	account := func(paid, events, unmatched, adjustments, current int64, corrected bool) Account {
		revision := 1 + events + adjustments
		if corrected {
			revision++
		}
		return Account{Kind: "PURCHASE", Face: 1000, Paid: paid, Revision: revision, Unmatched: unmatched, Corrected: corrected, Adjustments: adjustments, Current: current}
	}
	for name, c := range map[string]struct {
		account Account
		want    Position
	}{
		"lower":               {account(0, 0, 0, 1, 100, false), Position{100, 100, "OUT", "OPEN"}},
		"higher after paying": {account(1000, 1, 1, 1, 1500, false), Position{1500, 500, "OUT", "PARTIAL"}},
		"exactly paid":        {account(400, 1, 1, 1, 400, false), Position{400, 0, "OUT", "SETTLED"}},
		"paid too much":       {account(1000, 1, 1, 1, 100, false), Position{100, 900, "IN", "OVERPAID"}},
		"above original face": {account(1500, 2, 2, 1, 1500, false), Position{1500, 0, "OUT", "SETTLED"}},
		"never happened":      {account(0, 0, 0, 1, 0, false), Position{0, 0, "OUT", "CANCELLED"}},
		"never happened paid": {account(300, 1, 1, 1, 0, false), Position{0, 300, "IN", "OVERPAID"}},
		"undone and reversed": {account(200, 1, 1, 2, 1000, true), Position{0, 200, "IN", "OVERPAID"}},
	} {
		if got, err := c.account.Position(); err != nil || got != c.want {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
	for name, a := range map[string]Account{
		"sale":             {Kind: "SALE", Face: 10, Revision: 2, Adjustments: 1, Current: 5},
		"missing revision": {Kind: "PURCHASE", Face: 10, Revision: 1, Adjustments: 1, Current: 5},
		"stray amount":     {Kind: "PURCHASE", Face: 10, Revision: 1, Current: 5},
		"negative":         {Kind: "PURCHASE", Face: 10, Revision: 2, Adjustments: 1, Current: -1},
		"too large":        {Kind: "PURCHASE", Face: 10, Revision: 2, Adjustments: 1, Current: ceiling + 1},
		"negative count":   {Kind: "PURCHASE", Face: 10, Revision: 2, Adjustments: -1},
	} {
		if _, err := a.Position(); err != ErrUnavailable {
			t.Fatal(name, err)
		}
	}
}

func TestAdjustedPurchaseRefund(t *testing.T) {
	a := Account{Kind: "PURCHASE", Face: 1000, Paid: 1000, Revision: 3, Unmatched: 1, Adjustments: 1, Current: 100}
	settle := Command{Kind: "SETTLE", Method: "PIX", Amount: 1, Revision: 3, Digest: another}
	result(t, a, settle, Event{}, ErrConflict)
	refund := Command{Kind: "REFUND", Method: "PIX", Amount: 901, Revision: 3, Digest: another}
	result(t, a, refund, Event{}, ErrConflict)
	refund.Amount = 900
	event := Event{Kind: "REFUND", Method: "PIX", Amount: 900, Direction: "IN", Digest: another}
	result(t, a, refund, event, nil)
	a.Paid, a.Revision, a.Unmatched = 100, 4, 2
	if p, err := a.Position(); err != nil || p.State != "SETTLED" {
		t.Fatal(p, err)
	}
	// The recorded refund stays matchable and reversible on a settled account.
	result(t, a, Command{Kind: "MATCH", Original: &event, Amount: 900, Direction: "IN", Digest: another, Revision: 4},
		Event{Kind: "MATCH", Method: "PIX", Amount: 900, Direction: "IN"}, nil)
	result(t, a, Command{Kind: "REVERSE", Original: &event, Revision: 4}, Event{Kind: "REVERSE", Method: "PIX", Amount: 900, Direction: "OUT"}, nil)
	// A plain account still refuses refunds.
	plain := Account{Kind: "PURCHASE", Face: 1000, Paid: 1000, Revision: 2, Unmatched: 1}
	refund.Revision = 2
	result(t, plain, refund, Event{}, ErrConflict)
}
