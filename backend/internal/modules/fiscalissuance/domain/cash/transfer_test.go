package cash

import (
	"errors"
	"strings"
	"testing"
)

// B-BR-FIS-138. One bank transaction covers several accounts, never more
// than its own amount.
func TestTransferAllocation(t *testing.T) {
	d := strings.Repeat("a", 64)
	pay := func(kind, method string, amount, total int64) Event {
		direction := "OUT"
		if kind == "REFUND" {
			direction = "IN"
		}
		return Event{Kind: kind, Method: method, Direction: direction, Digest: d, Amount: amount, Total: total}
	}
	active := Transfer{Total: 1000, Allocated: 600, Direction: "OUT", Method: "PIX"}
	for _, test := range []struct {
		name  string
		state Transfer
		event Event
		want  int64
		err   error
	}{
		{"whole", Transfer{}, pay("SETTLE", "PIX", 1000, 1000), 1000, nil},
		{"first part", Transfer{}, pay("SETTLE", "PIX", 600, 1000), 600, nil},
		{"second part", active, pay("SETTLE", "PIX", 300, 1000), 900, nil},
		{"last part", active, pay("SETTLE", "PIX", 400, 1000), 1000, nil},
		{"over", active, pay("SETTLE", "PIX", 401, 1000), 0, ErrReference},
		{"other total", active, pay("SETTLE", "PIX", 100, 1100), 0, ErrReference},
		{"other method", active, pay("SETTLE", "CARD", 100, 1000), 0, ErrReference},
		{"other direction", active, pay("REFUND", "PIX", 100, 1000), 0, ErrReference},
		{"repeated whole", Transfer{Total: 500, Allocated: 500, Direction: "OUT", Method: "PIX"}, pay("SETTLE", "PIX", 500, 500), 0, ErrReference},
		{"larger than itself", Transfer{}, pay("SETTLE", "PIX", 1001, 1000), 0, ErrInvalid},
		{"no total", Transfer{}, pay("SETTLE", "PIX", 1000, 0), 1000, nil},
		{"negative total", Transfer{}, pay("SETTLE", "PIX", 1000, -1), 0, ErrInvalid},
		{"limit", Transfer{}, pay("SETTLE", "PIX", 1, 1_000_000_000_001), 0, ErrInvalid},
		{"follow-up", Transfer{}, pay("MATCH", "PIX", 1, 1), 0, ErrInvalid},
		{"stored excess", Transfer{Total: 10, Allocated: 11, Direction: "OUT", Method: "PIX"}, pay("SETTLE", "PIX", 1, 10), 0, ErrUnavailable},
		{"stored total only", Transfer{Total: 10}, pay("SETTLE", "PIX", 1, 10), 0, ErrUnavailable},
	} {
		if got, err := test.state.Allocate(test.event); got != test.want || !errors.Is(err, test.err) {
			t.Errorf("%s: %d %v", test.name, got, err)
		}
	}
	if !errors.Is(ErrReference, ErrConflict) {
		t.Fatal("a used reference must stay a conflict")
	}
}

func TestDividedTransferEvidence(t *testing.T) {
	d := strings.Repeat("b", 64)
	account := Account{Kind: "EXPENSE", Face: 1000, Revision: 1}
	command := Command{Kind: "SETTLE", Method: "PIX", Amount: 400, Total: 900, Digest: d, Revision: 1}
	event, err := Apply(account, command)
	if err != nil || event.Amount != 400 || event.Total != 900 {
		t.Fatal(event, err)
	}
	for _, total := range []int64{0, 400} {
		command.Total = total
		if whole, err := Apply(account, command); err != nil || whole.Total != 0 || whole.Whole() != 400 {
			t.Fatal("an omitted total is the amount", whole, err)
		}
	}
	command.Total = 399
	if _, err := Apply(account, command); !errors.Is(err, ErrInvalid) {
		t.Fatal("part above the transaction", err)
	}
	account.Paid, account.Revision, account.Unmatched = 400, 2, 1
	match := Command{Kind: "MATCH", Direction: "OUT", Digest: d, Revision: 2, Original: &event, Amount: 400}
	if _, err := Apply(account, match); !errors.Is(err, ErrConflict) {
		t.Fatal("the statement shows the whole transaction", err)
	}
	match.Amount = 900
	if got, err := Apply(account, match); err != nil || got.Amount != 400 || got.Total != 0 {
		t.Fatal(got, err)
	}
	if got, err := Apply(account, Command{Kind: "REVERSE", Revision: 2, Original: &event}); err != nil || got.Amount != 400 || got.Total != 0 {
		t.Fatal(got, err)
	}
	match.Total = 900
	if _, err := Apply(account, match); !errors.Is(err, ErrInvalid) {
		t.Fatal("a check cannot declare a total", err)
	}
	event.Total = 300
	match.Total, match.Amount = 0, 300
	if _, err := Apply(account, match); !errors.Is(err, ErrUnavailable) {
		t.Fatal("inconsistent stored total", err)
	}
}
