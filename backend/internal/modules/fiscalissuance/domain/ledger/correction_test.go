package ledger

import (
	"errors"
	"testing"
)

// B-BR-FIS-130. A wrong purchase stays in the journal. The difference is
// split between the stock still held and a variance for what already left.
func TestPurchaseCorrectionSplitsStockAndVariance(t *testing.T) {
	for name, c := range map[string]struct {
		stock, acquired, want, after          Balance
		quantity, value, stockValue, variance int64
	}{
		"price typed ten times too high after sales": {
			stock: Balance{60_000, 6_000}, acquired: Balance{100_000, 10_000}, value: -9_000,
			want: Balance{60_000, 600}, after: Balance{100_000, 1_000}, stockValue: -5_400, variance: 3_600},
		"nothing sold keeps the whole difference in stock": {
			stock: Balance{100_000, 10_000}, acquired: Balance{100_000, 10_000}, value: 500,
			want: Balance{100_000, 10_500}, after: Balance{100_000, 10_500}, stockValue: 500},
		"everything sold sends the whole difference to the variance": {
			acquired: Balance{100_000, 10_000}, value: -9_000, after: Balance{100_000, 1_000}, variance: 9_000},
		"fewer units received": {
			stock: Balance{60_000, 600}, acquired: Balance{100_000, 1_000}, quantity: -20_000,
			want: Balance{40_000, 500}, after: Balance{80_000, 1_000}, stockValue: -100, variance: -100},
		"purchase that never happened": {
			stock: Balance{150_000, 1_700}, acquired: Balance{100_000, 1_000}, quantity: -100_000, value: -1_000,
			want: Balance{50_000, 700}, stockValue: -1_000},
		"last units removed keep no residual value": {
			stock: Balance{1_000, 7}, acquired: Balance{3_000, 10}, quantity: -1_000, value: -3,
			after: Balance{2_000, 7}, stockValue: -7, variance: -4},
		"stock never falls below zero value": {
			stock: Balance{50_000, 10}, acquired: Balance{100_000, 10_000}, value: -9_000,
			want: Balance{50_000, 0}, after: Balance{100_000, 1_000}, stockValue: -10, variance: 8_990},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Apply(c.stock, Command{Kind: Correction, Acquired: &c.acquired, QuantityMilli: c.quantity, AmountCentavos: c.value})
			if err != nil {
				t.Fatal(err)
			}
			if p.After != c.want || p.AcquiredBefore != c.acquired || p.AcquiredAfter != c.after ||
				p.ValueDeltaCentavos != c.stockValue || p.AdjustmentCentavos != c.variance || p.QuantityDeltaMilli != c.quantity {
				t.Fatalf("%+v", p)
			}
			if p.RevenueCentavos != 0 || p.CostCentavos != 0 || p.ExpenseCentavos != 0 {
				t.Fatal("a correction must not rewrite sales, cost or expenses")
			}
			// The payable moves by exactly the declared difference.
			if p.ValueDeltaCentavos-p.AdjustmentCentavos != c.value || !p.ValidStockMovement(nil) {
				t.Fatal("difference does not reconcile")
			}
			undo, err := Apply(p.After, Command{Kind: Reversal, Original: &p, Acquired: &p.AcquiredAfter})
			if err != nil || undo.After != c.stock || undo.AcquiredAfter != c.acquired || undo.AdjustmentCentavos != -c.variance || !undo.ValidStockMovement(&p) {
				t.Fatal("reversal", undo, err)
			}
			for _, corrupt := range []func(*Posting){
				func(x *Posting) { x.AdjustmentCentavos++ }, func(x *Posting) { x.AcquiredAfter.ValueCentavos++ },
				func(x *Posting) { x.AcquiredBefore.QuantityMilli++ }, func(x *Posting) { x.CostCentavos = 1 },
			} {
				x := p
				corrupt(&x)
				if x.ValidStockMovement(nil) || undo.ValidStockMovement(&x) {
					t.Fatal("accepted corrupt correction")
				}
			}
		})
	}
}

func TestPurchaseCorrectionRefusals(t *testing.T) {
	stock, acquired := Balance{60_000, 6_000}, Balance{100_000, 10_000}
	apply := func(before Balance, acquired *Balance, q, v int64) error {
		p, err := Apply(before, Command{Kind: Correction, Acquired: acquired, QuantityMilli: q, AmountCentavos: v})
		if err != nil && p != (Posting{}) {
			t.Fatal("effects on failure")
		}
		return err
	}
	if err := apply(stock, &acquired, -60_001, 0); !errors.Is(err, ErrInsufficientStock) {
		t.Fatal(err)
	}
	void := Balance{}
	if err := apply(stock, &void, 1_000, 100); !errors.Is(err, ErrStale) {
		t.Fatal("corrected a purchase already cancelled", err)
	}
	for _, c := range []struct {
		acquired *Balance
		q, v     int64
	}{
		{&acquired, 0, 0}, {nil, 0, 1}, {&acquired, -100_000, 0}, {&acquired, 0, -10_000}, {&acquired, 0, -10_001},
		{&acquired, MaxQuantityMilli, 0}, {&acquired, 0, MaxValueCentavos}, {&acquired, -MaxQuantityMilli - 1, 0},
		{&acquired, 1 << 62, 0}, {&acquired, 0, -1 << 63}, {&Balance{QuantityMilli: -1}, 0, 1},
	} {
		if err := apply(stock, c.acquired, c.q, c.v); !errors.Is(err, ErrInvalid) {
			t.Fatal(c, err)
		}
	}
	for _, kind := range []Kind{Sale, Count, Expense, Purchase} {
		if _, err := Apply(stock, Command{Kind: kind, QuantityMilli: 1000, AmountCentavos: 10, Acquired: &acquired}); !errors.Is(err, ErrInvalid) {
			t.Fatal("unexpected purchase state", kind, err)
		}
	}
}

// The original purchase can only be reversed while no correction is active.
func TestCorrectedPurchaseReversalOrder(t *testing.T) {
	buy, err := Apply(Balance{}, Command{Kind: Purchase, QuantityMilli: 10_000, AmountCentavos: 1_000})
	if err != nil {
		t.Fatal(err)
	}
	first := buy.After
	fix, err := Apply(first, Command{Kind: Correction, Acquired: &first, AmountCentavos: -900})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(buy.After, Command{Kind: Reversal, Original: &buy, Acquired: &fix.AcquiredAfter}); !errors.Is(err, ErrStale) {
		t.Fatal("reversed a corrected purchase", err)
	}
	if _, err := Apply(fix.After, Command{Kind: Reversal, Original: &fix, Acquired: &first}); !errors.Is(err, ErrStale) {
		t.Fatal("reversed out of order", err)
	}
	if _, err := Apply(fix.After, Command{Kind: Reversal, Original: &fix}); !errors.Is(err, ErrStale) {
		t.Fatal("missing purchase state", err)
	}
	if _, err := Apply(fix.After, Command{Kind: Return, Original: &fix}); !errors.Is(err, ErrInvalid) {
		t.Fatal("returned a correction", err)
	}
}

// Conservation over an exhaustive small range: acquisition value always equals
// remaining stock plus cost already recognized minus the signed variance.
func TestPurchaseCorrectionConservation(t *testing.T) {
	for bought := int64(1); bought <= 7; bought++ {
		for paid := int64(1); paid <= 11; paid++ {
			buy, err := Apply(Balance{}, Command{Kind: Purchase, QuantityMilli: bought, AmountCentavos: paid})
			if err != nil {
				t.Fatal(err)
			}
			for sold := int64(0); sold <= bought; sold++ {
				before, cost := buy.After, int64(0)
				if sold > 0 {
					sale, err := Apply(before, Command{Kind: Sale, QuantityMilli: sold, AmountCentavos: 1})
					if err != nil {
						t.Fatal(err)
					}
					before, cost = sale.After, sale.CostCentavos
				}
				for q := -bought; q <= 3; q++ {
					for v := -paid; v <= 4; v++ {
						p, err := Apply(before, Command{Kind: Correction, Acquired: &buy.After, QuantityMilli: q, AmountCentavos: v})
						if err != nil {
							continue
						}
						if p.AcquiredAfter.ValueCentavos != p.After.ValueCentavos+cost-p.AdjustmentCentavos {
							t.Fatalf("%+v", p)
						}
						if sold == 0 && p.AdjustmentCentavos != 0 {
							t.Fatalf("variance without an issue %+v", p)
						}
					}
				}
			}
		}
	}
}
