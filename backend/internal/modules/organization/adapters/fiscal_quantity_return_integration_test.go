//go:build integration

package adapters_test

import (
	"fmt"
	"maps"
	"testing"
)

func quantityReturn(t *testing.T, kind, id string, quantity, revision int) fiscalBody {
	t.Helper()
	return fiscalCommand(t, fiscalBody{"kind": kind, "corrects_id": id, "quantity_milli": quantity, "expected_revision": revision})
}

// A receipt and all derived views refer to the same immutable portion.
func TestFiscalQuantityReturn(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "SHARE"
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "L", "quantity_milli": 3000, "amount_centavos": 41})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "L", "quantity_milli": 3000, "amount_centavos": 100})
	x.call(t, x.owner, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "55"}), 200, "", "")
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "L", "quantity_milli": 1000, "amount_centavos": 300})
	month, _ := x.fiscalMonth(t)
	first := quantityReturn(t, "CUSTOMER_RETURN", sale, 1000, 3)
	for i, amount := range []int{67, 33, 0} {
		cmd := first
		if i > 0 {
			cmd = quantityReturn(t, "CUSTOMER_RETURN", sale, 1000, 3+i)
		}
		wantFields(t, x.call(t, x.owner, fiscalPost, cmd, 200, "", ""), fiscalBody{"replayed": false})
		cost := []int{27, 14, 0}[i]
		x.stockAt(t, "", sku, 2000+1000*i, 341-cost)
		view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", ""))
		entries := view["entries"].([]any)
		wantFields(t, entries[0].(fiscalBody), fiscalBody{"kind": "CUSTOMER_RETURN", "corrects_id": sale, "quantity_delta_milli": 1000.0})
		wantFields(t, entries[len(entries)-2].(fiscalBody), fiscalBody{"returned": true, "acquired_quantity_milli": float64(2000 - i*1000), "acquired_value_centavos": float64(amount)})
		if len(view["drafts"].([]any)) != 0 {
			t.Fatal("returned sale kept draft")
		}
		wantFields(t, x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", ""), fiscalBody{"revenue_centavos": []string{"67", "33", "0"}[i], "cost_centavos": []string{"27", "14", "0"}[i], "open_drafts": 0.0})
		x.call(t, x.owner, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "55"}), 409, "CONFLICT", "")
		for _, kind := range []string{"RETURN", "REVERSAL"} {
			x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": kind, "original_id": sale}), 409, "CONFLICT", "")
		}
	}
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", sale, 1, 6), 409, "STOCK_CHANGED", "")
	x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": sku, "revision": 6}, 200, "", ""))
	changed := maps.Clone(first)
	changed["quantity_milli"] = 999
	x.call(t, x.owner, fiscalPost, changed, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, "/finance/periods/"+month+"/close", fiscalCommand(t, fiscalBody{"revision": 1}), 200, "", "")
	wantFields(t, x.call(t, x.owner, fiscalPost, first, 200, "", ""), fiscalBody{"replayed": true})
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", sale, 1, 6), 409, "PERIOD_LOCKED", "")
}

// The supplier credit follows corrected basis while the outgoing pool has another average.
func TestFiscalQuantityReturnSupplier(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "MIX"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 90})
	fix := x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 10, "expected_revision": 1})
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 140})
	for i := range 2 {
		cmd := quantityReturn(t, "SUPPLIER_RETURN", buy, 1000, 3+i)
		x.call(t, x.owner, fiscalPost, cmd, 200, "", "")
		x.stockAt(t, "", sku, 3000-1000*i, 180-60*i)
		view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", ""))
		entries := view["entries"].([]any)
		wantFields(t, entries[0].(fiscalBody), fiscalBody{"kind": "SUPPLIER_RETURN", "corrects_id": buy, "adjustment_centavos": -10.0, "value_delta_centavos": -60.0})
		wantFields(t, entries[len(entries)-1].(fiscalBody), fiscalBody{"returned": true, "acquired_value_centavos": float64(50 - 50*i)})
		wantFields(t, entries[len(entries)-2].(fiscalBody), fiscalBody{"returned": true})
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 1, "expected_revision": 4 + i}), 409, "CONFLICT", "")
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": fix}), 409, "CONFLICT", "")
		wantFields(t, x.call(t, x.owner, fiscalPost, cmd, 200, "", ""), fiscalBody{"replayed": true})
	}
	x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": sku, "revision": 5}, 200, "", ""))
}

// B-BR-FIS-277. A quantity return has no undo. Accepting one would restore the
// revenue or the purchase and leave the reduced account behind.
func TestFiscalQuantityReturnHasNoUndo(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FINAL"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 90})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100})
	for i, source := range []string{sale, buy} {
		cmd := quantityReturn(t, []string{"CUSTOMER_RETURN", "SUPPLIER_RETURN"}[i], source, 500, 2+i)
		x.call(t, x.owner, fiscalPost, cmd, 200, "", "")
		stock := x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", "")["stock"]
		for _, kind := range []string{"REVERSAL", "RETURN"} {
			x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": kind, "original_id": cmd["operation_id"]}), 409, "CONFLICT", "")
		}
		if after := x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", "")["stock"]; fmt.Sprint(after) != fmt.Sprint(stock) {
			t.Error("a refused undo changed the stock", stock, after)
		}
	}
}

// B-BR-FIS-277. Failure after the audit claim must release the operation.
// A retry with a corrected quantity is a first success, never a replay.
func TestFiscalQuantityReturnRace(t *testing.T) {
	for _, kind := range []string{"CUSTOMER_RETURN", "SUPPLIER_RETURN"} {
		t.Run(kind, func(t *testing.T) {
			x := expenseSplitFixture(t)
			_, home, other := twoPlaces(t, x)
			const sku = "RACE"
			source := x.fiscalEntry(t, at(home, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 41}))
			sale := x.fiscalEntry(t, at(home, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 70}))
			over, code := 1500, "STOCK_INSUFFICIENT"
			if kind == "CUSTOMER_RETURN" {
				source = sale
				over = 2100
				code = "STOCK_CHANGED"
			}
			bad := at(home, quantityReturn(t, kind, source, over, 2))
			x.call(t, x.owner, fiscalPost, bad, 409, code, "")
			x.stockAt(t, home, sku, 1000, 14)
			bad["quantity_milli"] = 100
			for _, extra := range []string{"unit", "sku", "original_id", "amount_centavos", "quantity_delta_milli", "expected_acquired_quantity_milli", "QUANTITY_MILLI"} {
				mixed := maps.Clone(bad)
				mixed[extra] = 100
				x.call(t, x.owner, fiscalPost, mixed, 400, "MALFORMED", "")
			}
			bad["establishment_id"] = other
			x.call(t, x.owner, fiscalPost, bad, 404, "NOT_FOUND", "")
			bad["establishment_id"] = home
			x.call(t, x.as(t, "DRIVER", "ORG"), fiscalPost, bad, 403, "FORBIDDEN", "fiscal.ledger.manage")
			wantFields(t, x.call(t, x.owner, fiscalPost, bad, 200, "", ""), fiscalBody{"replayed": false})
			requests := make([]fiscalBody, 6)
			for i := range requests {
				requests[i] = at(home, quantityReturn(t, kind, source, 500, 3))
			}
			if got := x.fiscalRace(t, requests); got[200] != 1 || got[409] != 5 {
				t.Fatal("racing returns", got)
			}
			view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, fiscalRead, at(home, fiscalBody{}), 200, "", ""))
			lines := view["entries"].([]any)
			if len(lines) != 4 {
				t.Fatalf("%d postings", len(lines))
			}
			if kind == "CUSTOMER_RETURN" {
				x.stockAt(t, home, sku, 1600, 22)
			} else {
				x.stockAt(t, home, sku, 400, 6)
			}
			for _, req := range requests {
				var audits int
				err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), req["operation_id"]).Scan(&audits)
				if err != nil || (audits == 1) != (lines[0].(fiscalBody)["operation_id"] == req["operation_id"]) {
					t.Fatal("inconsistent receipt", audits, err)
				}
			}
		})
	}
}
