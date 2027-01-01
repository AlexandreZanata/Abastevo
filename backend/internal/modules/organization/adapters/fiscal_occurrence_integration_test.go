//go:build integration

package adapters_test

import (
	"maps"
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

// B-BR-FIS-145. A count already holds every earlier fact of the item.
func TestFiscalOccurrenceAfterCount(t *testing.T) {
	x := expenseSplitFixture(t)
	month, day := x.fiscalMonth(t)
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	past := start.AddDate(0, -1, 0)
	old, on := past.Format("2006-01"), func(n int) string { return past.AddDate(0, 0, n-1).Format("2006-01-02") }
	post := func(fields fiscalBody, status int, code, field string) string {
		t.Helper()
		c := fiscalCommand(t, fields)
		x.call(t, x.owner, fiscalPost, c, status, code, field)
		return c["operation_id"].(string)
	}
	move := func(kind, sku string, quantity, amount int, on string) fiscalBody {
		f := fiscalBody{"kind": kind, "sku": sku, "unit": "UN", "quantity_milli": quantity, "occurred_on": on}
		if amount > 0 {
			f["amount_centavos"] = amount
		}
		return f
	}
	count := func(sku string, quantity, amount, revision int, on string) string {
		t.Helper()
		f := move("COUNT", sku, quantity, amount, on)
		f["expected_revision"] = revision
		return post(f, 200, "", "")
	}
	fix := func(id string, quantity, value, revision int) fiscalBody {
		return fiscalBody{"kind": "CORRECTION", "corrects_id": id, "quantity_delta_milli": quantity, "value_delta_centavos": value, "expected_revision": revision}
	}
	undo := func(id, on string) fiscalBody {
		f := fiscalBody{"kind": "REVERSAL", "original_id": id}
		if on != "" {
			f["occurred_on"] = on
		}
		return f
	}
	stock := func(sku string, quantity, value, revision float64) {
		t.Helper()
		wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": quantity, "value_centavos": value, "revision": revision})
	}
	const early = "occurred_on:TOO_EARLY"
	late := func(fields fiscalBody) { t.Helper(); post(fields, 422, "VALIDATION_FAILED", early) }
	changed := func(fields fiscalBody) { t.Helper(); post(fields, 409, "STOCK_CHANGED", "") }

	// Two of ten units were sold on day 10 and nobody recorded it before the count.
	bought := fiscalCommand(t, move("PURCHASE", "L-1", 10000, 100000, on(1)))
	x.call(t, x.owner, fiscalPost, bought, 200, "", "")
	counted := count("L-1", 8000, 0, 1, on(20))
	forgotten := move("SALE", "L-1", 2000, 30000, on(10))
	late(forgotten)
	late(move("WITHDRAWAL", "L-1", 2000, 0, on(19)))
	late(move("PURCHASE", "L-1", 5000, 50000, on(1)))
	stock("L-1", 8000, 80000, 2)
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"cost_centavos": "0", "adjustment_centavos": "-20000", "result_centavos": "-20000"})
	if x.call(t, x.owner, fiscalPost, bought, 200, "", "")["replayed"] != true {
		t.Fatal("a later count changed an old receipt")
	}
	// Undo the count, record the sale and count again.
	post(undo(counted, on(20)), 200, "", "")
	sold := post(forgotten, 200, "", "")
	again := count("L-1", 8000, 0, 4, on(20))
	stock("L-1", 8000, 80000, 5)
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"revenue_centavos": "30000", "cost_centavos": "20000", "adjustment_centavos": "0", "result_centavos": "10000"})
	// The count found no difference, so only its position protects it.
	changed(undo(sold, ""))
	stock("L-1", 8000, 80000, 5)
	post(undo(again, ""), 200, "", "")
	post(undo(sold, ""), 200, "", "")
	stock("L-1", 10000, 100000, 7)

	// Without undoing, record it from the day of the count on and count again.
	post(move("PURCHASE", "L-2", 10000, 100000, on(1)), 200, "", "")
	count("L-2", 8000, 0, 1, on(20))
	post(move("SALE", "L-2", 1000, 15000, on(25)), 200, "", "")
	late(move("SALE", "L-2", 2000, 30000, on(10)))
	post(move("SALE", "L-2", 2000, 30000, on(20)), 200, "", "")
	count("L-2", 7000, 20000, 4, day)
	stock("L-2", 7000, 70000, 5)

	// An opening is a count too. The latest day decides, whatever the order.
	post(move("OPENING", "L-3", 10000, 1000, on(15)), 200, "", "")
	late(move("PURCHASE", "L-3", 1000, 100, on(14)))
	post(move("PURCHASE", "L-3", 1000, 100, on(15)), 200, "", "")
	closing := count("L-3", 11000, 0, 2, on(18))
	late(move("SALE", "L-3", 1000, 900, on(17)))
	post(undo(closing, ""), 200, "", "")
	post(move("SALE", "L-3", 1000, 900, on(17)), 200, "", "")
	late(move("SALE", "L-3", 1000, 900, on(14)))
	post(move("SALE", "L-3", 1000, 900, day), 200, "", "")
	undated := move("PURCHASE", "L-3", 1000, 100, "")
	delete(undated, "occurred_on")
	post(undated, 200, "", "")
	opened := post(move("OPENING", "L-4", 10000, 1000, on(15)), 200, "", "")
	count("L-4", 10000, 0, 1, on(20))
	changed(undo(opened, ""))

	// The returned goods were already on the shelf when it was counted.
	post(move("PURCHASE", "L-5", 10000, 100000, on(1)), 200, "", "")
	back := post(move("SALE", "L-5", 2000, 30000, on(5)), 200, "", "")
	count("L-5", 10000, 20000, 2, on(20))
	late(fiscalBody{"kind": "RETURN", "original_id": back, "occurred_on": on(10)})
	stock("L-5", 10000, 100000, 3)
	post(fiscalBody{"kind": "RETURN", "original_id": back, "occurred_on": on(20)}, 200, "", "")

	// Ten units were typed as twelve. The count already took the difference out.
	typed := post(move("PURCHASE", "L-6", 12000, 120000, on(1)), 200, "", "")
	shelf := count("L-6", 10000, 0, 1, on(20))
	changed(fix(typed, -2000, -20000, 2))
	dated := fix(typed, -2000, 0, 2)
	dated["occurred_on"] = day
	changed(dated)
	stock("L-6", 10000, 100000, 2)
	price := post(fix(typed, 0, -12000, 2), 200, "", "") // The value has no units to count twice.
	stock("L-6", 10000, 90000, 3)
	post(undo(price, ""), 200, "", "")
	post(undo(shelf, ""), 200, "", "")
	units := post(fix(typed, -2000, -20000, 5), 200, "", "")
	stock("L-6", 10000, 100000, 6)
	shelf = count("L-6", 10000, 0, 6, day)
	changed(undo(units, ""))
	post(undo(shelf, ""), 200, "", "")
	post(undo(units, ""), 200, "", "")
	// A purchase that came after the count keeps its ordinary correction.
	count("L-6", 12000, 0, 9, day)
	next := post(move("PURCHASE", "L-6", 5000, 50000, day), 200, "", "")
	post(fix(next, -1000, -10000, 11), 200, "", "")
	stock("L-6", 16000, 160000, 12)

	// Nothing comes before an opening. It starts again from the balance before the fact, with no gain.
	before := x.fiscalResult(t, old)["adjustment_centavos"]
	opened = post(move("OPENING", "L-7", 10000, 1000, on(15)), 200, "", "")
	late(move("PURCHASE", "L-7", 4000, 400, on(10)))
	post(undo(opened, on(15)), 200, "", "")
	post(move("OPENING", "L-7", 6000, 600, on(1)), 200, "", "")
	post(move("PURCHASE", "L-7", 4000, 400, on(10)), 200, "", "")
	stock("L-7", 10000, 1000, 4)
	wantFields(t, x.fiscalResult(t, old), fiscalBody{"adjustment_centavos": before})

	// A purchase that never happened keeps no value, so what came later is undone first.
	never := post(move("PURCHASE", "L-8", 2000, 200, on(1)), 200, "", "")
	shelf = count("L-8", 1000, 0, 1, on(20))
	sold = post(move("SALE", "L-8", 1000, 900, on(25)), 200, "", "")
	changed(fix(never, -2000, -200, 3))
	post(fix(never, 0, -200, 3), 422, "VALIDATION_FAILED", "")
	changed(undo(shelf, ""))
	post(undo(sold, ""), 200, "", "")
	post(undo(shelf, ""), 200, "", "")
	post(fix(never, -2000, -200, 5), 200, "", "")
	stock("L-8", 0, 0, 6)
}

// One person counts while another records a sale made before the count.
func TestFiscalOccurrenceCountRace(t *testing.T) {
	x := expenseSplitFixture(t)
	_, day := x.fiscalMonth(t)
	today, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	ago := func(days int) string { return today.AddDate(0, 0, -days).Format("2006-01-02") }
	for _, sku := range []string{"R-1", "R-2", "R-3", "R-4", "R-5", "R-6"} {
		stock := fiscalBody{"sku": sku, "unit": "UN"}
		body := func(fields fiscalBody) fiscalBody { maps.Copy(fields, stock); return fiscalCommand(t, fields) }
		x.call(t, x.owner, fiscalPost, body(fiscalBody{"kind": "PURCHASE", "quantity_milli": 10000, "amount_centavos": 1000, "occurred_on": ago(9)}), 200, "", "")
		count := body(fiscalBody{"kind": "COUNT", "quantity_milli": 8000, "expected_revision": 1, "occurred_on": ago(2)})
		sale := body(fiscalBody{"kind": "SALE", "quantity_milli": 2000, "amount_centavos": 900, "occurred_on": ago(5)})
		codes := x.fiscalRace(t, []fiscalBody{count, sale})
		if codes[200] != 1 || codes[409]+codes[422] != 1 {
			t.Fatal("a count and an earlier sale were both applied", codes)
		}
		wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": 8000.0, "value_centavos": 800.0, "revision": 2.0})
	}
}
