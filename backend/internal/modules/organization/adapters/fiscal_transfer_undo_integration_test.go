//go:build integration

package adapters_test

import "testing"

// B-BR-FIS-206. A matching balance does not mean the transferred stock
// stayed put. A later purchase and sale are both active until reversed.
func TestFiscalTransferUndoAfterOffsettingMovements(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	for _, c := range []struct{ sku, place string }{{"ORIGIN", home}, {"DESTINATION", branch}} {
		t.Run(c.sku, func(t *testing.T) {
			post := func(place, kind string, quantity int) string {
				t.Helper()
				return x.fiscalEntry(t, at(place, fiscalBody{"kind": kind, "sku": c.sku, "unit": "UN", "quantity_milli": quantity, "amount_centavos": quantity}))
			}
			undo := func(id string) fiscalBody { return fiscalBody{"kind": "REVERSAL", "original_id": id} }
			post(home, "PURCHASE", 3000)
			sent := x.fiscalEntry(t, move(home, branch, c.sku, 1000, 1))
			bought := post(c.place, "PURCHASE", 1000)
			sold := post(c.place, "SALE", 1000)
			first := x.stockAt(t, home, c.sku, 2000, 2000)
			second := x.stockAt(t, branch, c.sku, 1000, 1000)
			x.call(t, x.owner, fiscalPost, fiscalCommand(t, undo(sent)), 409, "STOCK_CHANGED", "")
			if x.stockAt(t, home, c.sku, 2000, 2000) != first || x.stockAt(t, branch, c.sku, 1000, 1000) != second {
				t.Fatal("a refused transfer reversal changed a stock revision")
			}

			// Undoing all subsequent movements makes the transfer current again.
			x.fiscalEntry(t, undo(sold))
			x.fiscalEntry(t, undo(bought))
			x.fiscalEntry(t, undo(sent))
			x.stockAt(t, home, c.sku, 3000, 3000)
			x.stockAt(t, branch, c.sku, 0, 0)
		})
	}
}

// Repeated transfers can return both pools to exactly the same quantity
// and value. Even a share that rounds to zero still moves the product.
func TestFiscalTransferUndoAfterRoundTrip(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	const sku = "SYNTHETIC"
	x.fiscalEntry(t, at(home, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 1}))
	first := x.fiscalEntry(t, move(home, branch, sku, 1000, 1))
	x.stockAt(t, branch, sku, 1000, 0)
	back := x.fiscalEntry(t, move(branch, home, sku, 1000, 1))
	again := x.fiscalEntry(t, move(home, branch, sku, 1000, 3))
	undo := func(id string) fiscalBody { return fiscalBody{"kind": "REVERSAL", "original_id": id} }
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, undo(first)), 409, "STOCK_CHANGED", "")
	x.stockAt(t, home, sku, 2000, 1)
	x.stockAt(t, branch, sku, 1000, 0)
	x.fiscalEntry(t, undo(again))
	x.fiscalEntry(t, undo(back))
	x.fiscalEntry(t, undo(first))
	x.stockAt(t, home, sku, 3000, 1)
	x.stockAt(t, branch, sku, 0, 0)
}
