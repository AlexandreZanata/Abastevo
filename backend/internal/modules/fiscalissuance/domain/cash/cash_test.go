package cash

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

const (
	reference = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	another   = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	ceiling   = 1_000_000_000_000
	safe      = 9_007_199_254_740_991
)

func result(t *testing.T, a Account, cmd Command, want Event, failure error) {
	t.Helper()
	var before Event
	if cmd.Original != nil {
		before = *cmd.Original
	}
	got, err := Apply(a, cmd)
	if err != failure || got != want {
		t.Fatalf("%s on %s (rev %d) returned %v, expected %v, event matched=%t", cmd.Kind, a.Kind, a.Revision, err, failure, got == want)
	}
	if cmd.Original != nil && *cmd.Original != before {
		t.Fatal("mutated a stored event")
	}
}

func TestPositions(t *testing.T) {
	for kind, dir := range map[string]string{"SALE": "IN", "SERVICE": "IN", "PURCHASE": "OUT", "EXPENSE": "OUT"} {
		other := map[string]string{"IN": "OUT", "OUT": "IN"}[dir]
		for _, row := range []struct {
			account Account
			want    Position
		}{
			{Account{kind, 400, 0, 1, 0, false, 0, 0, false, 0}, Position{400, 400, dir, "OPEN"}},
			{Account{kind, 400, 125, 2, 1, false, 0, 0, false, 0}, Position{400, 275, dir, "PARTIAL"}},
			{Account{kind, 400, 400, 3, 0, false, 0, 0, false, 0}, Position{400, 0, dir, "SETTLED"}},
			{Account{kind, 400, 125, 3, 1, true, 0, 0, false, 0}, Position{0, 125, other, "OVERPAID"}},
			{Account{kind, 400, 0, 2, 0, true, 0, 0, false, 0}, Position{0, 0, dir, "CANCELLED"}},
			{Account{kind, 400, 0, 4, 2, true, 0, 0, false, 0}, Position{0, 0, dir, "CANCELLED"}},
		} {
			got, err := row.account.Position()
			if got != row.want || err != nil {
				t.Fatalf("%s want %+v, got %+v (%v)", kind, row.want, got, err)
			}
		}
	}
}

func TestStoredDataFailures(t *testing.T) {
	for _, a := range []Account{
		{}, {"COUNT", 1, 0, 1, 0, false, 0, 0, false, 0}, {"SALE", 0, 0, 1, 0, false, 0, 0, false, 0}, {"SALE", ceiling + 1, 0, 1, 0, false, 0, 0, false, 0},
		{"EXPENSE", 100, -1, 2, 0, false, 0, 0, false, 0}, {"PURCHASE", 99, 100, 2, 1, false, 0, 0, false, 0},
		{"SALE", 1, 0, 0, 0, false, 0, 0, false, 0}, {"SALE", 1, 0, safe + 1, 0, false, 0, 0, false, 0},
		{"SERVICE", 1, 0, 1, 0, true, 0, 0, false, 0}, {"SALE", 1, 1, 1, 0, false, 0, 0, false, 0},
		{"SALE", 100, 50, 2, 0, false, 0, 0, false, 0}, {"SALE", 100, 1, 4, 2, false, 0, 0, false, 0},
		{"SALE", 1, 1, 2, -1, false, 0, 0, false, 0}, {"SALE", 1, 1, 2, 2, false, 0, 0, false, 0},
		{"SALE", 1, 0, 2, 1, true, 0, 0, false, 0},
	} {
		if got, err := a.Position(); err != ErrUnavailable || got != (Position{}) {
			t.Fatalf("accepted impossible aggregate %+v", a)
		}
		result(t, a, Command{Kind: "SETTLE", Amount: 1, Method: "PIX", Digest: reference, Revision: 1}, Event{}, ErrUnavailable)
	}
	a := Account{"SALE", 100, 50, 2, 1, false, 0, 0, false, 0}
	original := Event{Kind: "SETTLE", Amount: 50, Method: "CASH", Direction: "IN", Digest: reference}
	for _, change := range []func(*Event){
		func(o *Event) { o.Amount = 0 }, func(o *Event) { o.Amount = 101 },
		func(o *Event) { o.Method = "cash" }, func(o *Event) { o.Digest = reference[:63] },
		func(o *Event) { o.Direction = "in" },
	} {
		o := original
		change(&o)
		result(t, a, Command{Kind: "REVERSE", Revision: 2, Original: &o}, Event{}, ErrUnavailable)
	}
}

func TestInvalidCommandsAndStaleRevision(t *testing.T) {
	a := Account{"SERVICE", 500, 200, 2, 1, false, 0, 0, false, 0}
	original := Event{Kind: "SETTLE", Amount: 200, Method: "CASH", Direction: "IN", Digest: reference}
	cmd := Command{Kind: "SETTLE", Amount: 300, Method: "PIX", Digest: another, Revision: 2}
	for _, change := range []func(*Command){
		func(c *Command) { c.Kind = "PAY" }, func(c *Command) { c.Kind = "settle" },
		func(c *Command) { c.Amount = 0 }, func(c *Command) { c.Amount = -1 }, func(c *Command) { c.Amount = ceiling + 1 },
		func(c *Command) { c.Method = "pix" }, func(c *Command) { c.Method = "" }, func(c *Command) { c.Direction = "IN" },
		func(c *Command) { c.Original = &original }, func(c *Command) { c.Digest = "" },
		func(c *Command) { c.Digest = reference[:63] }, func(c *Command) { c.Digest = reference + "0" },
		func(c *Command) { c.Digest = strings.ToUpper(reference) }, func(c *Command) { c.Digest = "Z" + reference[1:] },
		func(c *Command) { c.Revision = 0 }, func(c *Command) { c.Revision = math.MaxInt64 },
	} {
		c := cmd
		change(&c)
		result(t, a, c, Event{}, ErrInvalid)
	}
	for _, c := range []Command{
		{Kind: "MATCH", Amount: 200, Digest: reference, Direction: "IN", Method: "CASH", Revision: 2, Original: &original},
		{Kind: "MATCH", Amount: 200, Digest: reference, Direction: "in", Revision: 2, Original: &original},
		{Kind: "MATCH", Amount: 200, Direction: "IN", Revision: 2, Original: &original},
		{Kind: "MATCH", Digest: reference, Direction: "IN", Revision: 2, Original: &original},
		{Kind: "REVERSE", Revision: 2, Amount: 200, Original: &original},
		{Kind: "REVERSE", Revision: 2, Method: "CASH", Original: &original},
		{Kind: "REVERSE", Revision: 2, Direction: "OUT", Original: &original},
		{Kind: "REVERSE", Revision: 2, Digest: reference, Original: &original},
	} {
		result(t, a, c, Event{}, ErrInvalid)
	}
	for _, rev := range []int64{1, 3} {
		c := cmd
		c.Revision = rev
		result(t, a, c, Event{}, ErrConflict)
	}
	a.Revision, cmd.Revision = safe-2, safe-2
	result(t, a, cmd, Event{Kind: "SETTLE", Amount: 300, Direction: "IN", Method: "PIX", Digest: another}, nil)
	for _, limit := range []int64{safe - 1, safe} {
		a.Revision, cmd.Revision = limit, limit
		if _, err := a.Position(); err != nil {
			t.Fatal("safe position no longer readable")
		}
		result(t, a, cmd, Event{}, ErrConflict)
	}
}

func TestSettlementRefundAndReversalLimits(t *testing.T) {
	for _, method := range []string{"PIX", "CASH", "CARD", "TRANSFER", "OTHER"} {
		a := Account{"PURCHASE", ceiling, 0, 1, 0, false, 0, 0, false, 0}
		pay := Command{Kind: "SETTLE", Amount: ceiling, Method: method, Digest: reference, Revision: 1}
		settle := Event{Kind: "SETTLE", Amount: ceiling, Method: method, Digest: reference, Direction: "OUT"}
		result(t, a, pay, settle, nil)
		a.Paid, a.Revision, a.Unmatched = ceiling, 2, 1
		pay.Revision = 2
		result(t, a, pay, Event{}, ErrConflict)
		refund := Command{Kind: "REFUND", Amount: 1, Method: method, Digest: another, Revision: 2}
		result(t, a, refund, Event{}, ErrConflict)
		a.Corrected, a.Revision = true, 3
		pay.Revision, refund.Revision = 3, 3
		result(t, a, pay, Event{}, ErrConflict)
		returned := Event{Kind: "REFUND", Amount: 1, Method: method, Digest: another, Direction: "IN"}
		result(t, a, refund, returned, nil)
		a.Paid, a.Revision, a.Unmatched = ceiling-1, 4, 2
		refund.Amount, refund.Revision = ceiling, 4
		result(t, a, refund, Event{}, ErrConflict)
		result(t, a, Command{Kind: "REVERSE", Revision: 4, Original: &settle}, Event{}, ErrConflict)
		result(t, a, Command{Kind: "REVERSE", Revision: 4, Original: &returned}, Event{Kind: "REVERSE", Amount: 1, Method: method, Direction: "OUT"}, nil)
		a.Paid = ceiling
		result(t, a, Command{Kind: "REVERSE", Revision: 4, Original: &returned}, Event{}, ErrConflict)
	}
}

func TestStatementEvidenceAndCompensation(t *testing.T) {
	a := Account{"SERVICE", 500, 200, 2, 1, false, 0, 0, false, 0}
	o := Event{Kind: "SETTLE", Method: "CARD", Direction: "IN", Digest: reference, Amount: 200}
	match := Command{Kind: "MATCH", Direction: "IN", Amount: 200, Digest: reference, Revision: 2, Original: &o}
	result(t, a, match, Event{Kind: "MATCH", Method: "CARD", Amount: 200, Direction: "IN"}, nil)
	for _, change := range []func(*Command){
		func(c *Command) { c.Direction = "OUT" }, func(c *Command) { c.Digest = another }, func(c *Command) { c.Amount = 199 },
		func(c *Command) { c.Original = nil },
	} {
		c := match
		change(&c)
		result(t, a, c, Event{}, ErrConflict)
	}
	for _, change := range []func(*Event){
		func(o *Event) { o.Kind = "MATCH" }, func(o *Event) { o.Kind = "REVERSE" },
		func(o *Event) { o.Kind = "REFUND"; o.Direction = "OUT" }, func(o *Event) { o.Direction = "OUT" },
		func(o *Event) { o.Reversed = true },
	} {
		copyOf := o
		change(&copyOf)
		c := match
		c.Original = &copyOf
		result(t, a, c, Event{}, ErrConflict)
		result(t, a, Command{Kind: "REVERSE", Revision: 2, Original: &copyOf}, Event{}, ErrConflict)
	}
	// A stored unmatched original cannot coexist with a zero count.
	a.Unmatched, a.Revision = 0, 3
	result(t, a, Command{Kind: "REVERSE", Revision: 3, Original: &o}, Event{}, ErrUnavailable)
	o.Matched = true
	match.Revision = 3
	result(t, a, match, Event{}, ErrConflict)
	result(t, a, Command{Kind: "REVERSE", Revision: 3, Original: &o}, Event{Kind: "REVERSE", Amount: 200, Direction: "OUT", Method: "CARD"}, nil)
	for _, value := range []any{o, match} {
		if strings.Contains(fmt.Sprintf("%+v %#v", value, value), reference) {
			t.Fatal("digest in formatted diagnostics")
		}
	}
	encoded, err := json.Marshal(o)
	if err != nil || strings.Contains(string(encoded), reference) {
		t.Fatal("digest exposed")
	}
}
