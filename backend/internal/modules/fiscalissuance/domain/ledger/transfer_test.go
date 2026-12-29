package ledger

import (
	"errors"
	"math/rand/v2"
	"testing"
)

// B-BR-FIS-205. The value changes place and nothing else happens.
func TestMoveKeepsQuantityAndValue(t *testing.T) {
	out, in, err := Move(Balance{3_000, 1_000}, Balance{1_000, 500}, 1_000)
	if err != nil || out.After != (Balance{2_000, 667}) || in.After != (Balance{2_000, 833}) || out.Kind != Transfer || in.Kind != Transfer {
		t.Fatal(out, in, err)
	}
	// An emptied pool keeps no rounding residual.
	if out, in, err = Move(Balance{3_000, 1_000}, Balance{}, 3_000); err != nil || out.After != (Balance{}) || in.After != (Balance{3_000, 1_000}) {
		t.Fatal(out, in, err)
	}
	r := rand.New(rand.NewPCG(20, 5))
	for range 20_000 {
		from := Balance{1 + r.Int64N(MaxQuantityMilli), r.Int64N(MaxValueCentavos / 2)}
		to := Balance{1 + r.Int64N(MaxQuantityMilli/2), r.Int64N(MaxValueCentavos / 2)}
		quantity := 1 + r.Int64N(min(from.QuantityMilli, MaxQuantityMilli/2))
		out, in, err := Move(from, to, quantity)
		if err != nil {
			t.Fatal(from, to, quantity, err)
		}
		if out.QuantityDeltaMilli+in.QuantityDeltaMilli != 0 || out.ValueDeltaCentavos+in.ValueDeltaCentavos != 0 ||
			out.After.ValueCentavos+in.After.ValueCentavos != from.ValueCentavos+to.ValueCentavos {
			t.Fatal("value created or lost", from, to, quantity)
		}
		for _, p := range []Posting{out, in} {
			if p.RevenueCentavos|p.CostCentavos|p.ExpenseCentavos|p.AdjustmentCentavos|p.OpeningCentavos != 0 {
				t.Fatal("a transfer reached the result", p)
			}
			undo, err := Apply(p.After, Command{Kind: Reversal, Original: &p})
			if err != nil || undo.After != p.Before || !p.ValidStockMovement(nil) || !undo.ValidStockMovement(&p) {
				t.Fatal(p, undo, err)
			}
		}
	}
}

func TestMoveRefusals(t *testing.T) {
	for _, c := range []struct {
		from, to Balance
		quantity int64
		want     error
	}{
		{Balance{1_000, 10}, Balance{}, 1_001, ErrInsufficientStock},
		{Balance{}, Balance{1_000, 10}, 1, ErrInsufficientStock},
		{Balance{1_000, 10}, Balance{}, 0, ErrInvalid},
		{Balance{1_000, 10}, Balance{}, -1, ErrInvalid},
		{Balance{1_000, 10}, Balance{}, MaxQuantityMilli + 1, ErrInvalid},
		{Balance{1_000, 10}, Balance{MaxQuantityMilli, 1}, 1, ErrInvalid},
		{Balance{1_000, 10}, Balance{1, MaxValueCentavos}, 1_000, ErrInvalid},
		{Balance{0, 10}, Balance{}, 1, ErrInvalid},
		{Balance{1_000, 10}, Balance{0, 1}, 1, ErrInvalid},
	} {
		if out, in, err := Move(c.from, c.to, c.quantity); !errors.Is(err, c.want) || out != (Posting{}) || in != (Posting{}) {
			t.Fatal(c, out, in, err)
		}
	}
	// One pool alone can never produce a transfer.
	if _, err := Apply(Balance{1_000, 10}, Command{Kind: Transfer, QuantityMilli: 1_000}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	out, _, _ := Move(Balance{1_000, 10}, Balance{}, 500)
	if _, err := Apply(Balance{400, 4}, Command{Kind: Reversal, Original: &out}); !errors.Is(err, ErrStale) {
		t.Fatal("undid a transfer after another movement", err)
	}
	if _, err := Apply(out.After, Command{Kind: Return, Original: &out}); !errors.Is(err, ErrInvalid) {
		t.Fatal("returned a transfer", err)
	}
	for _, change := range []func(*Posting){
		func(p *Posting) { p.AdjustmentCentavos = 1 },
		func(p *Posting) { p.RevenueCentavos = 1 },
		func(p *Posting) { p.After.ValueCentavos++; p.ValueDeltaCentavos++ },
	} {
		broken := out
		change(&broken)
		if broken.ValidStockMovement(nil) {
			t.Fatal("accepted a corrupt transfer", broken)
		}
	}
}
