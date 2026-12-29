//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"sync"
	"testing"
)

type fiscalBody = map[string]any

func fiscalCommand(t *testing.T, fields fiscalBody) fiscalBody {
	t.Helper()
	out := fiscalBody{"schema_version": 1, "operation_id": onboardingID(t)}
	maps.Copy(out, fields)
	return out
}

// post records one entry and returns its operation ID.
func (x splitFixture) fiscalEntry(t *testing.T, fields fiscalBody) string {
	t.Helper()
	c := fiscalCommand(t, fields)
	x.call(t, x.owner, fiscalPost, c, 200, "", "")
	return c["operation_id"].(string)
}

func (x splitFixture) fiscalStock(t *testing.T, sku string) fiscalBody {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalItem", x.call(t, x.owner, "/fiscal/stock/read", fiscalBody{"sku": sku}, 200, "", ""))
}

func (x splitFixture) fiscalAccount(t *testing.T, entry string) fiscalBody {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": entry}, 200, "", ""))["item"].(fiscalBody)
}

func (x splitFixture) fiscalMonth(t *testing.T) (month, day string) {
	t.Helper()
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM'),
		to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM-DD') FROM organizations WHERE org_id=$1`, x.scope.OrgID().String()).Scan(&month, &day); err != nil {
		t.Fatal(err)
	}
	return month, day
}

func wantFields(t *testing.T, got fiscalBody, want fiscalBody) {
	t.Helper()
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("%s: want %v, got %v in %v", key, value, got[key], got)
		}
	}
}

// BUC-FIS-130. A purchase typed ten times too high is corrected after a sale.
func TestFiscalPurchaseCorrection(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-1"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 100000, "amount_centavos": 10000})
	x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 40000, "amount_centavos": 9000})
	month, _ := x.fiscalMonth(t)
	settle := fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": buy, "revision": 1, "amount_centavos": 10000, "method": "PIX", "reference": "SYNTHETIC-1301"})
	x.call(t, x.finance, fiscalCashRecord, settle, 200, "", "")

	fix := fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": -9000, "expected_revision": 1})
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalPost, fix, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, x.owner, fiscalPost, fix, 409, "STOCK_CHANGED", "") // The sale moved the item.
	fix["expected_revision"] = 2
	x.call(t, x.owner, fiscalPost, fix, 200, "", "")
	if x.call(t, x.owner, fiscalPost, fix, 200, "", "")["replayed"] != true {
		t.Fatal("correction was repeated")
	}
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": 60000.0, "value_centavos": 600.0, "revision": 3.0})
	wantFields(t, x.valid(t, "EnterpriseFiscalReport", x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", "")),
		fiscalBody{"revenue_centavos": "9000", "cost_centavos": "4000", "expense_centavos": "0", "adjustment_centavos": "3600", "result_centavos": "8600"})
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"face_centavos": 10000.0, "due_centavos": 1000.0, "paid_centavos": 10000.0,
		"balance_centavos": 9000.0, "state": "OVERPAID", "direction": "IN", "revision": 3.0})

	view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))["entries"].([]any)
	wantFields(t, view[0].(fiscalBody), fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "original_id": "", "value_delta_centavos": -5400.0, "adjustment_centavos": 3600.0, "corrected": nil})
	wantFields(t, view[2].(fiscalBody), fiscalBody{"kind": "PURCHASE", "acquired_quantity_milli": 100000.0, "acquired_value_centavos": 1000.0, "corrected": nil, "value_delta_centavos": 10000.0})
	card := x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": sku, "revision": 3}, 200, "", ""))["movements"].([]any)
	wantFields(t, card[0].(fiscalBody), fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "value_after_centavos": 600.0})

	// The supplier returns the difference and the account closes at the new value.
	refund := fiscalCommand(t, fiscalBody{"kind": "REFUND", "entry_id": buy, "revision": 3, "amount_centavos": 9000, "method": "PIX", "reference": "SYNTHETIC-1302"})
	x.call(t, x.finance, fiscalCashRecord, refund, 200, "", "")
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"state": "SETTLED", "balance_centavos": 0.0, "revision": 4.0, "unmatched": 2.0})

	// Neither the purchase nor an older state can be reversed around it.
	reverse := func(id string, status int, code string) fiscalBody {
		c := fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": id})
		x.call(t, x.owner, fiscalPost, c, status, code, "")
		return c
	}
	reverse(buy, 409, "STOCK_CHANGED")
	second := x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": -10000, "value_delta_centavos": 0, "expected_revision": 3})
	reverse(fix["operation_id"].(string), 409, "STOCK_CHANGED")
	undo := reverse(second, 200, "")["operation_id"].(string)
	reverse(fix["operation_id"].(string), 200, "")
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": 60000.0, "value_centavos": 6000.0, "revision": 6.0})
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 10000.0, "paid_centavos": 1000.0, "state": "PARTIAL"})
	card = x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": sku, "revision": 6}, 200, "", ""))["movements"].([]any)
	wantFields(t, card[1].(fiscalBody), fiscalBody{"kind": "REVERSAL", "operation_id": undo, "corrects_id": buy, "original_id": second})
	report := x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", "")
	wantFields(t, report, fiscalBody{"adjustment_centavos": "0", "result_centavos": "5000"})
}

func TestFiscalPurchaseCorrectionRefusals(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-2"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "KG", "quantity_milli": 5000, "amount_centavos": 5000})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "KG", "quantity_milli": 4000, "amount_centavos": 9000})
	fix := func(id any, q, v, revision int) fiscalBody {
		return fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": id, "quantity_delta_milli": q, "value_delta_centavos": v, "expected_revision": revision})
	}
	x.call(t, x.owner, fiscalPost, fix(buy, -1001, 0, 2), 409, "STOCK_INSUFFICIENT", "")
	x.call(t, x.owner, fiscalPost, fix(sale, 0, 1, 2), 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, fiscalPost, fix(onboardingID(t), 0, 1, 2), 404, "NOT_FOUND", "")
	x.call(t, x.owner, fiscalPost, fix(buy, 0, 0, 2), 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, fiscalPost, fix(buy, 0, -5000, 2), 422, "VALIDATION_FAILED", "")
	for field, value := range (fiscalBody{"sku": sku, "amount_centavos": 1, "original_id": buy, "corrects_id": nil, "VALUE_DELTA_CENTAVOS": 1, "expense_category": "RENT", "revision": 1}) {
		bad := fix(buy, 0, 1, 2)
		bad[field] = value
		x.call(t, x.owner, fiscalPost, bad, 400, "MALFORMED", "")
	}
	missing := fix(buy, 0, 1, 2)
	delete(missing, "quantity_delta_milli")
	x.call(t, x.owner, fiscalPost, missing, 400, "MALFORMED", "")
	stray := fiscalCommand(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 10, "value_delta_centavos": 1})
	x.call(t, x.owner, fiscalPost, stray, 400, "MALFORMED", "")

	// Everything left the shelf: the whole difference is a variance.
	x.fiscalEntry(t, fiscalBody{"kind": "WITHDRAWAL", "sku": sku, "unit": "KG", "quantity_milli": 1000})
	correction := fix(buy, 0, 250, 3)
	x.call(t, x.owner, fiscalPost, correction, 200, "", "")
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": 0.0, "value_centavos": 0.0, "revision": 4.0})
	month, _ := x.fiscalMonth(t)
	wantFields(t, x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", ""),
		fiscalBody{"cost_centavos": "4000", "expense_centavos": "1000", "adjustment_centavos": "-250"})
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 5250.0, "state": "OPEN"})
	if status := x.call(t, x.owner, "/lifecycle/open-items", fiscalBody{}, 200, "", ""); status["open_items"].(fiscalBody)["open_payables"] != 1.0 {
		t.Fatal("corrected payable missing", status)
	}
	x.call(t, x.owner, "/finance/periods/"+month+"/close", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.call(t, x.owner, fiscalPost, fix(buy, 0, 1, 4), 409, "PERIOD_LOCKED", "")
}

// fiscalRace posts every entry at once from two people and counts the statuses.
func (x splitFixture) fiscalRace(t *testing.T, bodies []fiscalBody) map[int]int {
	t.Helper()
	var group sync.WaitGroup
	start, codes := make(chan struct{}), make(chan int, len(bodies))
	for i, fields := range bodies {
		person := []matrixPerson{x.owner, x.finance}[i%2]
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalPost, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", person.csrf)
		r.AddCookie(person.cookie)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, r); codes <- w.Code })
	}
	close(start)
	group.Wait()
	close(codes)
	count := map[int]int{}
	for code := range codes {
		count[code]++
	}
	return count
}

// Two people review the same purchase. Only one difference is recorded.
func TestFiscalPurchaseCorrectionRace(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-3"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 900})
	bodies := make([]fiscalBody, 6)
	for i := range bodies {
		bodies[i] = fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 100, "expected_revision": 1})
	}
	count := x.fiscalRace(t, bodies)
	if count[200] != 1 || count[409] != 5 {
		t.Fatal("competing corrections", count)
	}
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"value_centavos": 1000.0, "revision": 2.0})
}

// B-BR-FIS-130. A fresh stock revision does not make an old purchase state right.
func TestFiscalPurchaseCorrectionReviewedState(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-5"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 100000, "amount_centavos": 10000})
	fix := func(value, revision, quantityNow, valueNow int) fiscalBody {
		return fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": value,
			"expected_revision": revision, "expected_acquired_quantity_milli": quantityNow, "expected_acquired_value_centavos": valueNow})
	}
	first := fix(-1000, 1, 100000, 10000)
	x.call(t, x.owner, fiscalPost, first, 200, "", "")
	// The other person still sees 10000 and wants 8000.
	x.call(t, x.finance, fiscalPost, fix(-2000, 2, 100000, 10000), 409, "STOCK_CHANGED", "")
	x.call(t, x.finance, fiscalPost, fix(-1000, 2, 99999, 9000), 409, "STOCK_CHANGED", "")
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 9000.0, "revision": 2.0})
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"value_centavos": 9000.0, "revision": 2.0})
	x.call(t, x.finance, fiscalPost, fix(-1000, 2, 100000, 9000), 200, "", "")
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 8000.0})
	if x.call(t, x.owner, fiscalPost, first, 200, "", "")["replayed"] != true {
		t.Fatal("a receipt depends on the current state")
	}
	for _, field := range []string{"expected_acquired_quantity_milli", "expected_acquired_value_centavos"} {
		alone, zero, null := fix(1, 3, 100000, 8000), fix(1, 3, 100000, 8000), fix(1, 3, 100000, 8000)
		delete(alone, field)
		x.call(t, x.owner, fiscalPost, alone, 400, "MALFORMED", "")
		zero[field], null[field] = 0, nil
		x.call(t, x.owner, fiscalPost, zero, 422, "VALIDATION_FAILED", "")
		x.call(t, x.owner, fiscalPost, null, 400, "MALFORMED", "")
	}
	// An older client sends no state. The undo of a correction restores the one before.
	older := x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 500, "expected_revision": 3})
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": older})
	x.call(t, x.owner, fiscalPost, fix(1, 5, 100000, 8500), 409, "STOCK_CHANGED", "")
	x.call(t, x.owner, fiscalPost, fix(1, 5, 100000, 8000), 200, "", "")
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 8001.0})
}

// Everyone reviewed the same purchase, each with a later stock revision.
func TestFiscalPurchaseCorrectionReviewedRace(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-6"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 900})
	bodies := make([]fiscalBody, 6)
	for i := range bodies {
		bodies[i] = fiscalCommand(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 100,
			"expected_revision": i + 1, "expected_acquired_quantity_milli": 3000, "expected_acquired_value_centavos": 900})
	}
	if count := x.fiscalRace(t, bodies); count[200] != 1 || count[409] != 5 {
		t.Fatal("corrections from one reviewed state", count)
	}
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"value_centavos": 1000.0, "revision": 2.0})
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 1000.0})
}

// B-BR-FIS-131. A plan only holds while it adds up to the amount owed.
func TestFiscalCorrectedPurchaseSchedule(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "FIX-4"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 1000})
	plan := func(revision, version, amount int) fiscalBody {
		return fiscalCommand(t, fiscalBody{"entry_id": buy, "revision": revision, "schedule_revision": version, "installments": []any{fiscalBody{"due_date": "2099-01-05", "amount_centavos": amount}}})
	}
	const schedule = "/fiscal/cash/schedule"
	x.call(t, x.finance, schedule, plan(1, 0, 1000), 200, "", "")
	fix := x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 500, "expected_revision": 1})
	terms := func() fiscalBody {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalCashTerms", x.call(t, x.finance, "/fiscal/cash/terms", fiscalBody{"entry_id": buy}, 200, "", ""))
	}
	agenda := func(period string) fiscalBody {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalCashAgenda", x.call(t, x.finance, "/fiscal/cash/agenda", fiscalBody{"period": period}, 200, "", ""))
	}
	if v := terms(); len(v["installments"].([]any)) != 0 || v["schedule_revision"] != 1.0 {
		t.Fatal("outdated plan still applies", v)
	}
	wantFields(t, agenda("UNDATED"), fiscalBody{"payable_centavos": "1500"})
	wantFields(t, agenda("2099-01"), fiscalBody{"payable_centavos": "0"})
	x.call(t, x.finance, schedule, plan(2, 1, 1000), 422, "VALIDATION_FAILED", "")
	x.call(t, x.finance, schedule, plan(2, 1, 1500), 200, "", "")
	wantFields(t, agenda("2099-01"), fiscalBody{"payable_centavos": "1500"})
	wantFields(t, agenda("UNDATED"), fiscalBody{"payable_centavos": "0"})
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": fix})
	wantFields(t, agenda("UNDATED"), fiscalBody{"payable_centavos": "1000"})
	month, _ := x.fiscalMonth(t)
	wantFields(t, x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""), fiscalBody{"payable_centavos": "1000"})

	// A purchase that never happened owes nothing and accepts no plan.
	x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": -1000, "value_delta_centavos": -1000, "expected_revision": 3})
	wantFields(t, terms()["item"].(fiscalBody), fiscalBody{"state": "CANCELLED", "due_centavos": 0.0})
	wantFields(t, agenda("UNDATED"), fiscalBody{"payable_centavos": "0"})
	x.call(t, x.finance, schedule, plan(4, 2, 1000), 409, "CONFLICT", "")
}

// BUC-FIS-135. A purchase typed in the wrong unit is undone and typed again.
func TestFiscalUnitChange(t *testing.T) {
	x := expenseSplitFixture(t)
	const sku = "UNIT-1"
	buy := func(unit string) fiscalBody {
		return fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": unit, "quantity_milli": 2000, "amount_centavos": 800}
	}
	refused := func(fields fiscalBody) {
		t.Helper()
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, fields), 422, "STOCK_PRODUCT_MISMATCH", "")
	}
	first := x.fiscalEntry(t, buy("UN"))
	refused(buy("KG"))
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": first})
	x.fiscalEntry(t, buy("KG"))
	refused(buy("UN"))
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"unit": "KG", "quantity_milli": 2000.0, "value_centavos": 800.0, "revision": 3.0})
	card := x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": sku, "revision": 3}, 200, "", ""))
	wantFields(t, card, fiscalBody{"unit": "KG"})
	rows := card["movements"].([]any)
	wantFields(t, rows[0].(fiscalBody), fiscalBody{"unit": nil, "kind": "PURCHASE"})
	wantFields(t, rows[1].(fiscalBody), fiscalBody{"unit": "UN", "kind": "REVERSAL"})
	wantFields(t, rows[2].(fiscalBody), fiscalBody{"unit": "UN", "operation_id": first})
	x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))

	// Zero in stock is not enough. A sale, a return or a use really happened.
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "KG", "quantity_milli": 2000, "amount_centavos": 900})
	refused(buy("UN"))
	x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sale})
	x.fiscalEntry(t, fiscalBody{"kind": "WITHDRAWAL", "sku": sku, "unit": "KG", "quantity_milli": 2000})
	refused(buy("UN"))
	refused(fiscalBody{"kind": "COUNT", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100, "expected_revision": 6})
}
