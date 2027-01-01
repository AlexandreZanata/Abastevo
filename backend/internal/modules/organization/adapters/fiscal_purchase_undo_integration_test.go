//go:build integration

package adapters_test

import "testing"

// B-BR-FIS-130. A sale and its return restore stock but both remain active.
func TestFiscalPurchaseUndoAfterSaleAndReturn(t *testing.T) {
	x := expenseSplitFixture(t)
	purchase := func(sku string) string {
		t.Helper()
		return x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 100})
	}
	sale := func(sku string) string {
		t.Helper()
		return x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 80})
	}
	undo := func(id string) fiscalBody { return fiscalBody{"kind": "REVERSAL", "original_id": id} }
	const sku = "ITEM"
	buy := purchase(sku)
	x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sale(sku)})
	revision := x.stockAt(t, "", sku, 2000, 100)
	open := fiscalBody{"state": "OPEN", "due_centavos": 100.0, "revision": 1.0}
	wantFields(t, x.fiscalAccount(t, buy), open)
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, undo(buy)), 409, "STOCK_CHANGED", "")
	if x.stockAt(t, "", sku, 2000, 100) != revision {
		t.Fatal("a refused purchase reversal changed the stock revision")
	}
	wantFields(t, x.fiscalAccount(t, buy), open)
	x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 20, "expected_revision": revision})
	x.stockAt(t, "", sku, 2000, 120)
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"state": "OPEN", "due_centavos": 120.0})

	// An earlier opening stays intact. A count with no difference still
	// protects the purchase until all later movements have been undone.
	x.fiscalEntry(t, fiscalBody{"kind": "OPENING", "sku": "OTHER", "unit": "UN", "quantity_milli": 500, "amount_centavos": 25})
	other := purchase("OTHER")
	x.fiscalEntry(t, undo(sale("OTHER")))
	count := x.fiscalEntry(t, fiscalBody{"kind": "COUNT", "sku": "OTHER", "unit": "UN", "quantity_milli": 2500, "expected_revision": 4})
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, undo(other)), 409, "STOCK_CHANGED", "")
	x.fiscalEntry(t, undo(count))
	x.fiscalEntry(t, undo(other))
	x.stockAt(t, "", "OTHER", 500, 25)
	wantFields(t, x.fiscalAccount(t, other), fiscalBody{"state": "CANCELLED", "due_centavos": 0.0})
}
