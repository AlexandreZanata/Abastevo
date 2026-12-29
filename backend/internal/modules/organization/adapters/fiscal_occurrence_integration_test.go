//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

// BUC-FIS-145 and 146. December is recorded in the month it happened.
func TestFiscalOccurrenceDay(t *testing.T) {
	x := expenseSplitFixture(t)
	month, day := x.fiscalMonth(t)
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	past := start.AddDate(0, -1, 0)
	old, on := past.Format("2006-01"), func(n int) string { return past.AddDate(0, 0, n-1).Format("2006-01-02") }
	tomorrow := func() string { d, _ := time.Parse("2006-01-02", day); return d.AddDate(0, 0, 2).Format("2006-01-02") }()
	refused := func(path string, person matrixPerson, fields fiscalBody, reason string) {
		t.Helper()
		x.call(t, person, path, fiscalCommand(t, fields), 422, "VALIDATION_FAILED", "occurred_on:"+reason)
	}
	rent := fiscalBody{"kind": "EXPENSE", "amount_centavos": 7000, "occurred_on": on(10)}
	expense := x.fiscalEntry(t, rent)
	today := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 100})
	wantFields(t, x.fiscalAccount(t, today), fiscalBody{"occurred_on": nil})
	wantFields(t, x.fiscalAccount(t, expense), fiscalBody{"occurred_on": on(10)})
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"expense_centavos": "7000", "entries": 1.0})
	wantFields(t, x.fiscalResult(t, month), fiscalBody{"expense_centavos": "100", "entries": 1.0})
	for _, c := range []struct{ day, reason string }{{tomorrow, "AFTER_TODAY"}, {"1999-12-31", "TOO_EARLY"}} {
		rent["occurred_on"] = c.day
		refused(fiscalPost, x.owner, rent, c.reason)
	}
	for _, bad := range []any{nil, ""} {
		rent["occurred_on"] = bad
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, rent), 400, "MALFORMED", "")
	}
	rent["occurred_on"] = "2026-02-30"
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, rent), 422, "VALIDATION_FAILED", "")

	pay := func(revision int, on any, ref string) fiscalBody {
		return fiscalBody{"kind": "SETTLE", "entry_id": expense, "revision": revision, "amount_centavos": 1000, "method": "PIX", "reference": ref, "occurred_on": on}
	}
	refused(fiscalCashRecord, x.finance, pay(1, on(9), "SYNTHETIC-1451"), "TOO_EARLY")
	refused(fiscalCashRecord, x.finance, pay(1, tomorrow, "SYNTHETIC-1451"), "AFTER_TODAY")
	first := fiscalCommand(t, pay(1, on(12), "SYNTHETIC-1451"))
	x.call(t, x.finance, fiscalCashRecord, first, 200, "", "")
	first["occurred_on"] = on(13)
	x.call(t, x.finance, fiscalCashRecord, first, 409, "OPERATION_ID_REUSED", "")
	match := fiscalBody{"kind": "MATCH", "entry_id": expense, "revision": 2, "original_id": first["operation_id"], "amount_centavos": 1000, "direction": "OUT", "reference": "SYNTHETIC-1451", "occurred_on": on(12)}
	x.fiscalCash(t, 422, "VALIDATION_FAILED", match)
	undo := fiscalBody{"kind": "REVERSE", "entry_id": expense, "revision": 2, "original_id": first["operation_id"], "occurred_on": on(11)}
	refused(fiscalCashRecord, x.finance, undo, "TOO_EARLY")
	undo["occurred_on"] = on(12)
	x.fiscalCash(t, 200, "", undo)
	x.fiscalCash(t, 200, "", pay(3, on(20), "SYNTHETIC-1452"))
	flow := func(month string) fiscalBody {
		return x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""))
	}
	wantFields(t, flow(old), fiscalBody{"inflow_centavos": "1000", "outflow_centavos": "2000", "payable_centavos": "6000"})
	wantFields(t, flow(month), fiscalBody{"inflow_centavos": "0", "outflow_centavos": "0", "payable_centavos": "100"})
	feed := x.valid(t, "EnterpriseFiscalCashMovements", x.call(t, x.finance, "/fiscal/cash/movements", fiscalBody{"month": old}, 200, "", ""))
	wantFields(t, feed["items"].([]any)[0].(fiscalBody), fiscalBody{"reporting_day": on(20), "origin_day": on(10)})
	wantFields(t, feed["items"].([]any)[0].(fiscalBody)["event"].(fiscalBody), fiscalBody{"occurred_on": on(20), "kind": "SETTLE"})
	wantFields(t, feed["items"].([]any)[1].(fiscalBody)["event"].(fiscalBody), fiscalBody{"occurred_on": on(12), "kind": "REVERSE"})
	events := x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": expense}, 200, "", ""))["events"].([]any)
	wantFields(t, events[0].(fiscalBody), fiscalBody{"occurred_on": on(20)})

	// Stock follows the order of the records. The month follows the day.
	x.fiscalEntry(t, fiscalBody{"kind": "OPENING", "sku": "DAY-1", "unit": "UN", "quantity_milli": 10000, "amount_centavos": 1000, "occurred_on": on(1)})
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "DAY-1", "unit": "UN", "quantity_milli": 10000, "amount_centavos": 3000, "occurred_on": on(5)})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": "DAY-1", "unit": "UN", "quantity_milli": 5000, "amount_centavos": 2500, "occurred_on": on(3)})
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"revenue_centavos": "2500", "cost_centavos": "1000"})
	card := x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": "DAY-1", "revision": 3}, 200, "", ""))
	wantFields(t, card["movements"].([]any)[0].(fiscalBody), fiscalBody{"operation_id": sale, "reporting_day": on(3)})
	fix := fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": -100, "expected_revision": 3, "occurred_on": on(4)}
	refused(fiscalPost, x.owner, fix, "TOO_EARLY")
	fix["occurred_on"] = on(5)
	x.fiscalEntry(t, fix)
	back := fiscalBody{"kind": "RETURN", "original_id": sale, "occurred_on": on(2)}
	refused(fiscalPost, x.owner, back, "TOO_EARLY")
	back["occurred_on"] = on(3)
	x.fiscalEntry(t, back)
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"revenue_centavos": "0", "cost_centavos": "0"})
	overview := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))
	wantFields(t, overview["entries"].([]any)[0].(fiscalBody), fiscalBody{"occurred_on": on(3)})

	// The opening cash of the first day already contains what came before it.
	x.call(t, x.finance, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 9000, "occurred_on": on(15)}), 200, "", "")
	wantFields(t, flow(old)["balance"].(fiscalBody), fiscalBody{"opening_day": on(15), "closing_centavos": "8000"})

	// The gate looks at the day of the fact, not at the day of the record.
	x.call(t, x.owner, "/finance/periods/"+old+"/close", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	rent["occurred_on"] = on(28)
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, rent), 409, "PERIOD_LOCKED", "")
	x.fiscalCash(t, 409, "PERIOD_LOCKED", pay(4, on(28), "SYNTHETIC-1453"))
	x.fiscalCash(t, 200, "", pay(4, day, "SYNTHETIC-1453"))
	delete(rent, "occurred_on")
	x.fiscalEntry(t, rent)
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"expense_centavos": "7000"})
}

// B-BR-FIS-145. A late count never turns later movements into a loss.
func TestFiscalOccurrenceCount(t *testing.T) {
	x := expenseSplitFixture(t)
	month, day := x.fiscalMonth(t)
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	past := start.AddDate(0, -1, 0)
	old, on := past.Format("2006-01"), func(n int) string { return past.AddDate(0, 0, n-1).Format("2006-01-02") }
	buy := func(sku string, quantity, amount int, day string) string {
		return x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": quantity, "amount_centavos": amount, "occurred_on": day})
	}
	count := func(sku string, quantity, revision int, day any, status int, code, field string) string {
		t.Helper()
		fields := fiscalBody{"kind": "COUNT", "sku": sku, "unit": "UN", "quantity_milli": quantity, "expected_revision": revision}
		if day != nil {
			fields["occurred_on"] = day
		}
		c := fiscalCommand(t, fields)
		x.call(t, x.owner, fiscalPost, c, status, code, field)
		return c["operation_id"].(string)
	}
	const early = "occurred_on:TOO_EARLY"
	buy("C-1", 100000, 10000, on(5))
	buy("C-1", 50000, 5000, day)
	count("C-1", 90000, 2, on(20), 422, "VALIDATION_FAILED", early)
	count("C-1", 90000, 1, on(20), 409, "STOCK_CHANGED", "")
	wantFields(t, x.fiscalStock(t, "C-1"), fiscalBody{"quantity_milli": 150000.0, "value_centavos": 15000.0, "revision": 2.0})
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"adjustment_centavos": "0"})
	count("C-1", 140000, 2, day, 200, "", "")
	wantFields(t, x.fiscalStock(t, "C-1"), fiscalBody{"quantity_milli": 140000.0, "value_centavos": 14000.0})

	// The count of the last day, typed the next morning with nothing in between.
	buy("C-2", 100000, 10000, on(20))
	count("C-2", 90000, 1, on(19), 422, "VALIDATION_FAILED", early)
	typo := count("C-2", 9000, 1, on(28), 200, "", "")
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": typo}) // Dated today, as in the panel.
	count("C-2", 90000, 3, on(20), 200, "", "")
	wantFields(t, x.fiscalStock(t, "C-2"), fiscalBody{"quantity_milli": 90000.0, "value_centavos": 9000.0, "revision": 4.0})
	// The typo of 91 units stays in its month and its undo in this one, with the count of C-1.
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"adjustment_centavos": "-10100"})
	wantFields(t, x.fiscalResult(t, month), fiscalBody{"adjustment_centavos": "8100"})

	// Records out of order: the latest day counts, not the latest record. A return is a real movement.
	buy("C-3", 10000, 1000, on(15))
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": "C-3", "unit": "UN", "quantity_milli": 2000, "amount_centavos": 900, "occurred_on": on(3)})
	count("C-3", 8000, 2, on(14), 422, "VALIDATION_FAILED", early)
	x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sale})
	count("C-3", 10000, 3, on(15), 422, "VALIDATION_FAILED", early)
	count("C-3", 10000, 3, nil, 200, "", "")

	// The first count of an item has nothing before it.
	first := fiscalCommand(t, fiscalBody{"kind": "COUNT", "sku": "C-4", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100, "expected_revision": 0, "occurred_on": on(1)})
	x.call(t, x.owner, fiscalPost, first, 200, "", "")
	buy("C-4", 1000, 100, on(9))
	if x.call(t, x.owner, fiscalPost, first, 200, "", "")["replayed"] != true {
		t.Fatal("a later movement changed an old receipt")
	}
}
