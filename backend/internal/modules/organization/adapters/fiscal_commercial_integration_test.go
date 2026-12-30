//go:build integration

package adapters_test

import (
	"maps"
	"testing"
	"time"
)

func orderCommand(t *testing.T, number string) fiscalBody {
	t.Helper()
	return fiscalCommand(t, fiscalBody{"kind": "COMMERCIAL", "document": fiscalBody{
		"external_number": number, "model": "55", "discount_centavos": 10, "freight_centavos": 5,
		"items":    []fiscalBody{{"sku": "SHIRT", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100}, {"sku": "SHIRT", "unit": "UN", "quantity_milli": 2000, "amount_centavos": 200}},
		"payments": []fiscalBody{{"method": "PIX", "amount_centavos": 200}, {"method": "CASH", "amount_centavos": 95}},
	}})
}

func TestFiscalCommercialAtomicOrder(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	purchase := func(place string, qty int) {
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "PURCHASE", "sku": "SHIRT", "unit": "UN", "quantity_milli": qty, "amount_centavos": 200}))
	}
	purchase(home, 2000)
	cmd := at(home, orderCommand(t, "51"))
	id := cmd["operation_id"].(string)
	x.call(t, x.owner, fiscalPost, cmd, 409, "STOCK_INSUFFICIENT", "")
	x.stockAt(t, home, "SHIRT", 2000, 200)
	var count int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND (operation_id=$2 OR target_id=$2)`, x.scope.OrgID().String(), id).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial order", count, err)
	}
	purchase(home, 2000)
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalPost, cmd, 403, "FORBIDDEN", "fiscal.ledger.manage")
	for _, replay := range []bool{false, true} {
		got := x.call(t, x.owner, fiscalPost, cmd, 200, "", "")
		wantFields(t, got, fiscalBody{"replayed": replay, "operation_id": id})
	}
	x.stockAt(t, home, "SHIRT", 1000, 100)
	view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, fiscalRead, at(home, fiscalBody{}), 200, "", ""))
	drafts := view["drafts"].([]any)
	if len(drafts) != 1 {
		t.Fatal("drafts", len(drafts))
	}
	draft := drafts[0].(fiscalBody)
	wantFields(t, draft, fiscalBody{"document_id": id, "sale_id": id, "model": "55"})
	var child string
	for _, v := range view["entries"].([]any) {
		e := v.(fiscalBody)
		if e["kind"] != "SALE" {
			continue
		}
		if e["operation_id"] == id {
			wantFields(t, e, fiscalBody{"document_id": id, "line_number": 1.0, "revenue_centavos": 99.0})
		} else {
			child = e["operation_id"].(string)
			wantFields(t, e, fiscalBody{"document_id": id, "line_number": 2.0, "revenue_centavos": 196.0})
		}
	}
	if child == "" {
		t.Fatal("missing child sale")
	}
	for _, sale := range []string{id, child} {
		for _, kind := range []string{"RETURN", "REVERSAL"} {
			x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": kind, "original_id": sale}), 409, "CONFLICT", "")
		}
		x.call(t, x.owner, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "65"}), 409, "CONFLICT", "")
	}
	// A different branch can use its own number. A changed retry cannot.
	purchase(branch, 3000)
	retry := maps.Clone(cmd)
	retry["establishment_id"] = branch
	x.call(t, x.owner, fiscalPost, retry, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, fiscalPost, at(branch, orderCommand(t, "51")), 200, "", "")
	x.stockAt(t, branch, "SHIRT", 0, 0)
	// Only the second line changes. The original draft is retired as a whole.
	x.fiscalEntry(t, at(home, quantityReturn(t, "CUSTOMER_RETURN", child, 1000, 4)))
	left := x.call(t, x.owner, fiscalRead, at(home, fiscalBody{}), 200, "", "")
	if len(left["drafts"].([]any)) != 0 {
		t.Fatal("remaining line reopened the draft")
	}
	wantFields(t, x.fiscalAccount(t, id), fiscalBody{"due_centavos": 197.0, "balance_centavos": 98.0, "state": "OVERPAID"})
}

func TestFiscalCommercialNumberRace(t *testing.T) {
	x := expenseSplitFixture(t)
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "SHIRT", "unit": "UN", "quantity_milli": 30000, "amount_centavos": 3000})
	for _, key := range []string{"external_number", "discount_centavos", "payments", "items", "freight_centavos"} {
		cmd := orderCommand(t, "7")
		delete(cmd["document"].(fiscalBody), key)
		x.call(t, x.owner, fiscalPost, cmd, 400, "MALFORMED", "")
	}
	req := make([]fiscalBody, 4)
	for i := range req {
		req[i] = orderCommand(t, "7")
	}
	if got := x.fiscalRace(t, req); got[200] != 1 || got[409] != 3 {
		t.Fatal(got)
	}
	x.stockAt(t, "", "SHIRT", 27000, 2700)
}

func TestFiscalCommercialOccurrence(t *testing.T) {
	x := expenseSplitFixture(t)
	_, day := x.fiscalMonth(t)
	now, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	past := now.AddDate(0, 0, -2).Format(time.DateOnly)
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "SHIRT", "unit": "UN", "quantity_milli": 3000, "amount_centavos": 300, "occurred_on": past})
	cmd := orderCommand(t, "71")
	cmd["occurred_on"] = past
	x.call(t, x.owner, fiscalPost, cmd, 200, "", "")
	id := cmd["operation_id"].(string)
	wantFields(t, x.fiscalAccount(t, id), fiscalBody{"occurred_on": past, "due_centavos": 295.0})
	var drafts int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_fiscal_drafts WHERE org_id=$1 AND sale_id=$2 AND reporting_day=$3::date`, x.scope.OrgID().String(), id, day).Scan(&drafts); err != nil || drafts != 1 {
		t.Fatal("draft must keep its preparation day", drafts, err)
	}
}
