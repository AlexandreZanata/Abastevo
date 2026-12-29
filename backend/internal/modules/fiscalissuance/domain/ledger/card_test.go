package ledger

import "testing"

// B-BR-FIS-033. Existing original facts determine full returns even
// when another purchase changes the average cost before the return.
func TestStockMovementConsistency(t *testing.T) {
	apply := func(before Balance, c Command) Posting {
		t.Helper()
		p, err := Apply(before, c)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	purchase := apply(Balance{}, Command{Kind: Purchase, QuantityMilli: 3000, AmountCentavos: 1})
	sale := apply(purchase.After, Command{Kind: Sale, QuantityMilli: 2000, AmountCentavos: 120})
	restock := apply(sale.After, Command{Kind: Purchase, QuantityMilli: 2000, AmountCentavos: 300})
	for _, p := range []Posting{purchase, sale, restock,
		apply(sale.After, Command{Kind: Withdrawal, QuantityMilli: 1000}),
		apply(restock.After, Command{Kind: Count, QuantityMilli: 3000}),
		apply(restock.After, Command{Kind: Count, QuantityMilli: 1000}),
		apply(restock.After, Command{Kind: Count, QuantityMilli: 4000, AmountCentavos: 5}),
	} {
		reverse := apply(p.After, Command{Kind: Reversal, Original: &p})
		if !p.ValidStockMovement(nil) || !reverse.ValidStockMovement(&p) {
			t.Fatal("original or reversal rejected", p.Kind)
		}
		if p.ValidStockMovement(&sale) || reverse.ValidStockMovement(nil) {
			t.Fatal("unexpected source binding")
		}
		for _, bad := range []func(*Posting){
			func(x *Posting) { x.QuantityDeltaMilli++ }, func(x *Posting) { x.Before.QuantityMilli = -1 },
			func(x *Posting) { x.After.ValueCentavos++ }, func(x *Posting) { x.RevenueCentavos = -7 }, func(x *Posting) { x.AdjustmentCentavos++ },
		} {
			x := p
			bad(&x)
			if x.ValidStockMovement(nil) || reverse.ValidStockMovement(&x) {
				t.Fatal("accepted corrupt posting")
			}
		}
	}
	ret := apply(restock.After, Command{Kind: Return, Original: &sale})
	if !ret.ValidStockMovement(&sale) || ret.CostCentavos != -1 || ret.ValidStockMovement(&purchase) {
		t.Fatal("return lost original cost")
	}
	ret.CostCentavos = -200
	if ret.ValidStockMovement(&sale) {
		t.Fatal("revalued return")
	}
	for _, kind := range []Kind{Service, Expense} {
		direct := apply(Balance{}, Command{Kind: kind, AmountCentavos: 123})
		if direct.ValidStockMovement(nil) || apply(Balance{}, Command{Kind: Reversal, Original: &direct}).ValidStockMovement(&direct) {
			t.Fatal("non-stock fact in stock card")
		}
	}
}
