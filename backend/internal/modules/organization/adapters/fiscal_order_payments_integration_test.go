//go:build integration

package adapters_test

import (
	"strings"
	"testing"
)

// B-BR-FIS-278 and 279. Two net sales of 99 and 196 share four payments.
func orderForCash(t *testing.T, x splitFixture) fiscalBody {
	t.Helper()
	for i, sku := range []string{"BACK-1", "BACK-2"} {
		x.fiscalEntry(t, fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": 1000 * (i + 1), "amount_centavos": 50})
	}
	return fiscalCommand(t, fiscalBody{"kind": "COMMERCIAL", "document": fiscalBody{
		"external_number": "901", "model": "55", "discount_centavos": 10, "freight_centavos": 5,
		"items": []fiscalBody{
			{"sku": "BACK-1", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100},
			{"sku": "BACK-2", "unit": "UN", "quantity_milli": 2000, "amount_centavos": 200},
		},
		"payments": []fiscalBody{
			{"method": "PIX", "amount_centavos": 100},
			{"method": "CREDIT_CARD", "amount_centavos": 100},
			{"method": "DEBIT_CARD", "amount_centavos": 80},
			{"method": "CASH", "amount_centavos": 15},
		},
	}})
}

func TestFiscalOrderPayments(t *testing.T) {
	x := expenseSplitFixture(t)
	cmd := orderForCash(t, x)
	id := cmd["operation_id"].(string)
	for _, replay := range []bool{false, true} {
		wantFields(t, x.call(t, x.owner, fiscalPost, cmd, 200, "", ""), fiscalBody{"operation_id": id, "replayed": replay})
	}
	month, _ := x.fiscalMonth(t)
	// B-BR-FIS-278. The month has one sale to a customer, not one per product.
	report := func(drafts float64) {
		t.Helper()
		for _, service := range []fiscalBody{{"month": month}, {"month": month, "include_expenses": true}} {
			wantFields(t, x.call(t, x.owner, "/fiscal/report/read", service, 200, "", ""), fiscalBody{"sales": 1.0, "open_drafts": drafts})
		}
	}
	report(1)
	history := x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": id}, 200, "", "")
	item := history["item"].(fiscalBody)
	wantFields(t, item, fiscalBody{"face_centavos": 295.0, "due_centavos": 295.0, "paid_centavos": 295.0, "state": "SETTLED", "revision": 5.0, "unmatched": 4.0})
	events := history["events"].([]any)
	if len(events) != 4 {
		t.Fatal("wrong settlement count", len(events))
	}
	for i, method := range []string{"CASH", "CARD", "CARD", "PIX"} {
		wantFields(t, events[i].(fiscalBody), fiscalBody{"direction": "IN", "kind": "SETTLE", "amount_centavos": []float64{15, 80, 100, 100}[i], "method": method, "recorded_at": item["recorded_at"]})
	}
	var linked bool
	err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=4 AND bool_and(p.amount_centavos=c.amount_centavos AND c.entry_id=p.order_id
	    AND c.source_revision=p.payment_no AND a.action='fiscal.cash.recorded' AND a.target_id=p.order_id)
	    AND array_agg(p.method ORDER BY p.payment_no)=ARRAY['PIX','CREDIT_CARD','DEBIT_CARD','CASH']
	    FROM org_fiscal_order_payments p JOIN org_fiscal_cash c ON c.org_id=p.org_id AND c.operation_id=p.cash_id
	    JOIN org_audit_events a ON a.org_id=c.org_id AND a.operation_id=c.operation_id WHERE p.org_id=$1 AND p.order_id=$2`, x.scope.OrgID().String(), id).Scan(&linked)
	if err != nil || !linked {
		t.Fatal("payment evidence", err)
	}
	line := fiscalBody{"reference": "ORDER-" + strings.ToUpper(id) + "-1", "direction": "IN", "amount_centavos": 100}
	compare := x.call(t, x.finance, fiscalCashCompare, statementReview(line), 200, "", "")
	wantFields(t, compare["items"].([]any)[0].(fiscalBody), fiscalBody{"status": "READY"})
	var child string
	for _, raw := range x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", "")["entries"].([]any) {
		if e := raw.(fiscalBody); e["document_id"] == id && e["line_number"] == 2.0 {
			child = e["operation_id"].(string)
		}
	}
	if child == "" || child == id {
		t.Fatal("missing second sale")
	}
	x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": child}, 404, "NOT_FOUND", "")
	x.call(t, x.finance, fiscalTerms, fiscalBody{"entry_id": child}, 404, "NOT_FOUND", "")
	x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": child, "revision": 1, "amount_centavos": 10, "method": "PIX", "reference": "SYNTHETIC-279"}), 404, "NOT_FOUND", "")
	x.call(t, x.finance, fiscalSchedule, fiscalCommand(t, fiscalBody{"entry_id": child, "revision": 1, "schedule_revision": 0, "installments": []fiscalBody{{"due_date": "2099-12-31", "amount_centavos": 196}}}), 404, "NOT_FOUND", "")
	check := func(period, in, out string, open float64) {
		t.Helper()
		totals := fiscalBody{"receivable_centavos": in, "payable_centavos": out}
		summary := x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", "")
		if items := summary["items"].([]any); len(items) != 1 || items[0].(fiscalBody)["entry_id"] != id {
			t.Fatal("expected only the order account")
		}
		wantFields(t, summary, totals)
		for _, date := range []string{"UNDATED", "2099-12"} {
			a := x.call(t, x.finance, fiscalAgenda, fiscalBody{"period": date}, 200, "", "")
			if date == period {
				wantFields(t, a, totals)
			} else {
				wantFields(t, a, fiscalBody{"receivable_centavos": "0", "payable_centavos": "0"})
			}
		}
		age := x.call(t, x.finance, accountantAgeing, fiscalBody{}, 200, "", "")
		wantFields(t, age["receivable"].(fiscalBody), fiscalBody{"total_centavos": in})
		wantFields(t, age["payable"].(fiscalBody), fiscalBody{"total_centavos": out})
		closure := x.call(t, x.owner, "/lifecycle/open-items", fiscalBody{}, 200, "", "")
		wantFields(t, closure["open_items"].(fiscalBody), fiscalBody{"open_payables": open})
	}
	check("", "0", "0", 0)
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", child, 1000, 2), 200, "", "")
	wantFields(t, x.fiscalAccount(t, id), fiscalBody{"revision": 6.0, "face_centavos": 295.0, "due_centavos": 197.0, "returned": true, "direction": "OUT"})
	check("UNDATED", "0", "98", 1)
	report(0)
	x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, fiscalBody{"kind": "REVERSE", "entry_id": id, "revision": 6, "original_id": events[3].(fiscalBody)["operation_id"]}), 200, "", "")
	x.call(t, x.finance, fiscalSchedule, fiscalCommand(t, fiscalBody{"entry_id": id, "revision": 7, "schedule_revision": 0, "installments": []fiscalBody{{"due_date": "2099-12-31", "amount_centavos": 197}}}), 200, "", "")
	check("2099-12", "2", "0", 0)
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", id, 1000, 2), 200, "", "")
	check("UNDATED", "0", "97", 1)
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", child, 1000, 3), 200, "", "")
	wantFields(t, x.fiscalAccount(t, id), fiscalBody{"revision": 9.0, "due_centavos": 0.0, "paid_centavos": 195.0})
	check("UNDATED", "0", "195", 1)
	statementFlow(t, x, id, "REFUND", "OUT", "SYNTHETIC-279-REFUND", 195, 9)
	check("", "0", "0", 0)
	income := x.call(t, x.finance, accountantIncome, fiscalBody{"from": month, "to": month}, 200, "", "")
	wantFields(t, income["total"].(fiscalBody), fiscalBody{"gross_revenue_centavos": "295", "returned_centavos": "295", "revenue_centavos": "0", "cost_centavos": "0"})
}

// A conflict on the final payment must roll back the first three, all sales,
// stock, draft and audit reservations. Freeing the reference permits retry.
func TestFiscalOrderPaymentRollback(t *testing.T) {
	x := expenseSplitFixture(t)
	cmd := orderForCash(t, x)
	id := cmd["operation_id"].(string)
	ref := "ORDER-" + strings.ToUpper(id) + "-4"
	other := statementEntry(t, x, "SERVICE", 15)
	before := statementFlow(t, x, other, "SETTLE", "IN", ref, 15, 1)
	x.call(t, x.owner, fiscalPost, cmd, 409, "BANK_REFERENCE_IN_USE", "")
	x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": id}, 404, "NOT_FOUND", "")
	x.stockAt(t, "", "BACK-1", 1000, 50)
	x.stockAt(t, "", "BACK-2", 2000, 50)
	var found bool
	err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM org_audit_events WHERE org_id=$1 AND (operation_id=$2 OR target_id=$2))`, x.scope.OrgID().String(), id).Scan(&found)
	if err != nil || found {
		t.Fatal("failed order left an audit record", err)
	}
	x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, fiscalBody{"kind": "REVERSE", "entry_id": other, "revision": 2, "original_id": before["original_id"]}), 200, "", "")
	wantFields(t, x.call(t, x.owner, fiscalPost, cmd, 200, "", ""), fiscalBody{"replayed": false})
	wantFields(t, x.fiscalAccount(t, id), fiscalBody{"revision": 5.0, "paid_centavos": 295.0, "state": "SETTLED"})
}
