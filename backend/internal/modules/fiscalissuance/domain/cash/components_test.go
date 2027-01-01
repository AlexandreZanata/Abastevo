package cash

import "testing"

func TestComponentBankAmount(t *testing.T) {
	b := Components{Principal: 1000, Interest: 50, Discount: 20, Fee: 10}
	for _, v := range []struct {
		kind, dir string
		bank      int64
	}{{"SALE", "IN", 1020}, {"PURCHASE", "OUT", 1040}} {
		if got, err := b.Bank(v.dir); err != nil || got != v.bank {
			t.Fatal(got, err)
		}
		a := Account{Kind: v.kind, Face: 1000, Revision: 1}
		event, err := a.Settle(b, reference, "PIX", v.bank, 1)
		if err != nil || event.Amount != v.bank || event.Components != b {
			t.Fatal("wrong payment", err)
		}
		full := Account{Kind: v.kind, Face: 1000, Paid: 1000, Revision: 2, Unmatched: 1}
		matched, err := Apply(full, Command{Kind: "MATCH", Original: &event, Amount: v.bank, Direction: v.dir, Revision: 2, Digest: reference})
		if err != nil || matched.Amount != v.bank || matched.Components != (Components{}) {
			t.Fatal("match", err)
		}
		rev, err := Apply(full, Command{Kind: "REVERSE", Original: &event, Revision: 2})
		if err != nil || rev.Amount != v.bank || rev.Direction == v.dir || rev.Components != b {
			t.Fatal("reverse", err)
		}
		if _, err := a.Settle(b, reference, "PIX", v.bank-1, 1); err == nil {
			t.Fatal("overallocated")
		}
		if _, err := a.Settle(b, reference, "PIX", v.bank, 2); err != ErrConflict {
			t.Fatal("stale review", err)
		}
	}
	for _, bad := range []Components{{}, {Principal: -1}, {Principal: 1, Interest: -1}, {Principal: 2, Discount: 3, Interest: 10}, {Principal: 1, Discount: 1}, {Principal: 1, Fee: 1}, {Principal: ceiling, Interest: 1}, {Principal: 1, Fee: ceiling + 1}, {Principal: 1, Reason: "FORGIVEN"}} {
		if _, err := bad.Bank("IN"); err == nil {
			t.Fatal("bad component", bad)
		}
	}
}

func TestReasonedWriteOff(t *testing.T) {
	for _, v := range []struct{ kind, reason, wrong string }{{"SALE", "UNCOLLECTIBLE", "FORGIVEN"}, {"EXPENSE", "FORGIVEN", "UNCOLLECTIBLE"}} {
		a := Account{Kind: v.kind, Face: 1000, Revision: 1}
		w, err := a.WriteOff(1000, v.reason, 1)
		if err != nil || w.Amount != 0 || w.Components.Principal != 1000 || w.Components.Reason != v.reason {
			t.Fatal(err)
		}
		if _, err := a.WriteOff(999, v.reason, 1); err == nil {
			t.Fatal("partial write-off")
		}
		if _, err := a.WriteOff(1000, v.wrong, 1); err == nil {
			t.Fatal("reason")
		}
		a.Paid, a.ActiveWriteOffs, a.Revision = 1000, 1, 2
		if p, err := a.Position(); err != nil || p.Balance != 0 || p.State != "SETTLED" {
			t.Fatal("balance", err)
		}
		if _, err := a.WriteOff(1000, v.reason, 2); err == nil {
			t.Fatal("duplicate")
		}
		if _, err := Apply(a, Command{Kind: "MATCH", Amount: 1000, Direction: w.Direction, Digest: reference, Revision: 2, Original: &w}); err == nil {
			t.Fatal("matched noncash event")
		}
		undo, err := Apply(a, Command{Kind: "REVERSE", Revision: 2, Original: &w})
		if err != nil || undo.Amount != 0 || undo.Components != w.Components || undo.Direction == w.Direction {
			t.Fatal("reversal", err)
		}
	}
}
