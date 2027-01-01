//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

// BUC-FIS-141. A company with goods already on the shelf starts the ledger.
func TestFiscalOpeningStock(t *testing.T) {
	x := expenseSplitFixture(t)
	opening := func(sku string, quantity, amount int) fiscalBody {
		return fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": quantity, "amount_centavos": amount}
	}
	post := func(status int, code string, fields fiscalBody) string {
		t.Helper()
		c := fiscalCommand(t, fields)
		x.call(t, x.owner, fiscalPost, c, status, code, "")
		return c["operation_id"].(string)
	}
	first := post(200, "", opening("OPEN-1", 10000, 5000))
	month, _ := x.fiscalMonth(t)
	report := x.fiscalResult(t, month)
	wantFields(t, report, fiscalBody{"revenue_centavos": "0", "cost_centavos": "0", "expense_centavos": "0", "adjustment_centavos": "0", "result_centavos": "0", "entries": 1.0, "sales": 0.0})
	wantFields(t, x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""), fiscalBody{"payable_centavos": "0", "receivable_centavos": "0"})
	x.fiscalCash(t, 404, "NOT_FOUND", fiscalBody{"kind": "SETTLE", "entry_id": first, "revision": 1, "amount_centavos": 1, "method": "PIX", "reference": "SYNTHETIC-1411"})
	post(409, "OPENING_UNAVAILABLE", opening("OPEN-1", 1000, 100))
	post(422, "VALIDATION_FAILED", opening("OPEN-2", 1000, 0))
	missing := opening("OPEN-2", 1000, 1)
	delete(missing, "amount_centavos")
	post(422, "VALIDATION_FAILED", missing)

	// The first opening is replaced while nothing used it.
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": first})
	again := opening("OPEN-1", 8000, 4000)
	again["unit"] = "KG"
	post(200, "", again)
	sale := fiscalBody{"kind": "SALE", "sku": "OPEN-1", "unit": "KG", "quantity_milli": 2000, "amount_centavos": 3000}
	post(200, "", sale)
	report = x.fiscalResult(t, month)
	wantFields(t, report, fiscalBody{"revenue_centavos": "3000", "cost_centavos": "1000", "result_centavos": "2000"})
	bought := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "OPEN-3", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100})
	post(409, "OPENING_UNAVAILABLE", opening("OPEN-3", 1000, 100))
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": bought})
	post(200, "", opening("OPEN-3", 1000, 100))
	card := x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": "OPEN-1", "revision": 4}, 200, "", ""))
	kinds := []string{"SALE", "OPENING", "REVERSAL", "OPENING"}
	for i, m := range card["movements"].([]any) {
		if m.(fiscalBody)["kind"] != kinds[i] {
			t.Fatal("stock card", card)
		}
	}
	x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))
}

// BUC-FIS-142. Old debts are collected and paid without a new result.
func TestFiscalOpeningAccounts(t *testing.T) {
	x := expenseSplitFixture(t)
	receive := x.fiscalEntry(t, fiscalBody{"kind": "OPENING_RECEIVABLE", "amount_centavos": 9000})
	owe := x.fiscalEntry(t, fiscalBody{"kind": "OPENING_PAYABLE", "amount_centavos": 4000})
	month, _ := x.fiscalMonth(t)
	report := x.fiscalResult(t, month)
	wantFields(t, report, fiscalBody{"result_centavos": "0", "sales": 0.0, "entries": 2.0})
	cash := func() fiscalBody {
		return x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""))
	}
	wantFields(t, cash(), fiscalBody{"receivable_centavos": "9000", "payable_centavos": "4000", "balance": nil})
	open := func(want float64) {
		t.Helper()
		got := x.call(t, x.owner, "/lifecycle/open-items", fiscalBody{}, 200, "", "")["open_items"].(fiscalBody)["open_payables"]
		if got != want {
			t.Fatal("open payables", got, want)
		}
	}
	open(1)
	due := time.Now().AddDate(0, 0, 20).Format("2006-01-02")
	x.call(t, x.finance, "/fiscal/cash/schedule", fiscalCommand(t, fiscalBody{"entry_id": receive, "revision": 1, "schedule_revision": 0,
		"installments": []any{fiscalBody{"due_date": due, "amount_centavos": 9000}}}), 200, "", "")
	agenda := x.valid(t, "EnterpriseFiscalCashAgenda", x.call(t, x.finance, "/fiscal/cash/agenda", fiscalBody{"period": due[:7]}, 200, "", ""))
	wantFields(t, agenda["items"].([]any)[0].(fiscalBody), fiscalBody{"entry_id": receive, "kind": "OPENING_RECEIVABLE", "direction": "IN", "balance_centavos": 9000.0})
	undated := x.valid(t, "EnterpriseFiscalCashAgenda", x.call(t, x.finance, "/fiscal/cash/agenda", fiscalBody{"period": "UNDATED"}, 200, "", ""))
	wantFields(t, undated["items"].([]any)[0].(fiscalBody), fiscalBody{"entry_id": owe, "kind": "OPENING_PAYABLE", "direction": "OUT", "balance_centavos": 4000.0})

	settle := func(entry string, amount int, ref string) {
		t.Helper()
		x.fiscalCash(t, 200, "", fiscalBody{"kind": "SETTLE", "entry_id": entry, "revision": 1, "amount_centavos": amount, "method": "PIX", "reference": ref})
	}
	settle(receive, 6000, "SYNTHETIC-1421")
	settle(owe, 4000, "SYNTHETIC-1422")
	open(0)
	wantFields(t, cash(), fiscalBody{"inflow_centavos": "6000", "outflow_centavos": "4000", "receivable_centavos": "3000", "payable_centavos": "0"})
	x.valid(t, "EnterpriseFiscalCashMovements", x.call(t, x.finance, "/fiscal/cash/movements", fiscalBody{"month": month}, 200, "", ""))
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "RETURN", "original_id": receive}), 422, "VALIDATION_FAILED", "")
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": receive})
	wantFields(t, x.fiscalAccount(t, receive), fiscalBody{"state": "OVERPAID", "balance_centavos": 6000.0, "direction": "OUT"})
	open(1)
	overview := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))
	wantFields(t, overview["entries"].([]any)[0].(fiscalBody), fiscalBody{"kind": "REVERSAL", "opening_centavos": -9000.0, "revenue_centavos": 0.0})
	x.call(t, x.owner, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": owe, "model": "NFSE"}), 422, "VALIDATION_FAILED", "")
	report = x.fiscalResult(t, month)
	wantFields(t, report, fiscalBody{"result_centavos": "0"})
}

// BUC-FIS-143. The opening cash belongs to the finance role alone.
func TestFiscalOpeningCash(t *testing.T) {
	x := expenseSplitFixture(t)
	admin := x.as(t, "ADMIN", "ORG")
	expense := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 5000})
	settle := func(revision, amount int, ref string) {
		t.Helper()
		x.fiscalCash(t, 200, "", fiscalBody{"kind": "SETTLE", "entry_id": expense, "revision": revision, "amount_centavos": amount, "method": "CASH", "reference": ref})
	}
	settle(1, 1000, "SYNTHETIC-1431") // Already inside the counted cash.
	opening := fiscalCommand(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 20000})
	x.call(t, admin, fiscalPost, opening, 403, "FORBIDDEN", "fin.payment.record")
	x.call(t, x.finance, fiscalPost, opening, 200, "", "")
	if x.call(t, x.finance, fiscalPost, opening, 200, "", "")["replayed"] != true {
		t.Fatal("opening repeated")
	}
	second := fiscalCommand(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 1})
	x.call(t, x.owner, fiscalPost, second, 409, "OPENING_UNAVAILABLE", "")
	settle(2, 500, "SYNTHETIC-1432")
	month, _ := x.fiscalMonth(t)
	report := x.fiscalResult(t, month)
	wantFields(t, report, fiscalBody{"result_centavos": "-5000"})
	balance := func(month string) any {
		t.Helper()
		v := x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""))
		return v["balance"]
	}
	wantFields(t, balance(month).(fiscalBody), fiscalBody{"entry_id": opening["operation_id"], "opening_centavos": 20000.0, "closing_centavos": "19500"})
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	if balance(start.AddDate(0, -1, 0).Format("2006-01")) != nil {
		t.Fatal("balance before the opening")
	}
	wantFields(t, balance(start.AddDate(0, 1, 0).Format("2006-01")).(fiscalBody), fiscalBody{"closing_centavos": "19500"})
	hidden := func(want int) {
		t.Helper()
		entries := x.call(t, admin, "/fiscal/overview/read", fiscalBody{}, 200, "", "")["entries"].([]any)
		if len(entries) != want {
			t.Fatal("cash balance shown outside finance", entries)
		}
	}
	hidden(1)
	undo := fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": opening["operation_id"]})
	x.call(t, admin, fiscalPost, undo, 403, "FORBIDDEN", "fin.payment.record")
	x.call(t, x.finance, fiscalPost, undo, 200, "", "")
	hidden(1)
	if balance(month) != nil {
		t.Fatal("reversed opening still counts")
	}
	x.call(t, x.owner, fiscalPost, second, 200, "", "")
	wantFields(t, balance(month).(fiscalBody), fiscalBody{"closing_centavos": "1"})
}

// B-BR-FIS-143. Undoing a mistake moves no money into or out of the opening.
func TestFiscalOpeningCashUndo(t *testing.T) {
	x := expenseSplitFixture(t)
	month, day := x.fiscalMonth(t)
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	on := func(n int) string { return start.AddDate(0, -1, n-1).Format("2006-01-02") }
	bill := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 5000, "occurred_on": on(1)})
	work := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 5000, "occurred_on": on(1)})
	revision := map[string]int{bill: 1, work: 1}
	send := func(entry string, fields fiscalBody) string {
		t.Helper()
		c := fiscalCommand(t, fields)
		c["entry_id"], c["revision"] = entry, revision[entry]
		x.call(t, x.finance, fiscalCashRecord, c, 200, "", "")
		revision[entry]++
		return c["operation_id"].(string)
	}
	settle := func(entry, ref, day string) string {
		t.Helper()
		fields := fiscalBody{"kind": "SETTLE", "amount_centavos": 500, "method": "PIX", "reference": ref}
		if day != "" {
			fields["occurred_on"] = day
		}
		return send(entry, fields)
	}
	reverse := func(entry, payment string) {
		t.Helper()
		send(entry, fiscalBody{"kind": "REVERSE", "original_id": payment})
	}
	balance := func(month, want string) {
		t.Helper()
		v := x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""))
		wantFields(t, v["balance"].(fiscalBody), fiscalBody{"closing_centavos": want})
	}
	paid, received := settle(bill, "SYNTHETIC-1433", on(5)), settle(work, "SYNTHETIC-1434", on(5))
	x.call(t, x.finance, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 100000, "occurred_on": on(10)}), 200, "", "")
	balance(month, "100000")
	reverse(bill, paid)
	balance(month, "100000")
	reverse(work, received)
	balance(month, "100000")
	settle(bill, "SYNTHETIC-1433", on(5)) // The same payment again, on its true day.
	balance(month, "100000")
	reverse(bill, settle(bill, "SYNTHETIC-1435", on(6))) // Recorded after the opening, dated before it.
	balance(month, "100000")

	// A later payment and its undo both count, each in its own month.
	later := settle(bill, "SYNTHETIC-1436", on(12))
	balance(month, "99500")
	reverse(bill, later)
	balance(on(1)[:7], "99500")
	balance(month, "100000")
	settle(bill, "SYNTHETIC-1437", "") // Without a day it is a flow of today.
	balance(month, "99500")
	settle(work, "SYNTHETIC-1438", day)
	balance(month, "100000")
}

func (x splitFixture) fiscalResult(t *testing.T, month string) fiscalBody {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalReport", x.call(t, x.finance, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", ""))
}
