//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
)

func (x splitFixture) fiscalCash(t *testing.T, status int, code string, fields fiscalBody) string {
	t.Helper()
	c := fiscalCommand(t, fields)
	x.call(t, x.finance, fiscalCashRecord, c, status, code, "")
	return c["operation_id"].(string)
}

// BUC-FIS-137. A payment typed on the wrong account is reversed and recorded
// again with the same reference.
func TestFiscalReferenceAfterReversal(t *testing.T) {
	x := expenseSplitFixture(t)
	wrong := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 1000})
	right := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 1000})
	pay := func(entry string, revision int) fiscalBody {
		return fiscalBody{"kind": "SETTLE", "entry_id": entry, "revision": revision, "amount_centavos": 1000, "method": "PIX", "reference": "SYNTHETIC-1371"}
	}
	first := x.fiscalCash(t, 200, "", pay(wrong, 1))
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "MATCH", "entry_id": wrong, "revision": 2, "original_id": first, "amount_centavos": 1000, "direction": "OUT", "reference": "SYNTHETIC-1371"})
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", pay(right, 1))
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "REVERSE", "entry_id": wrong, "revision": 3, "original_id": first})
	second := x.fiscalCash(t, 200, "", pay(right, 1))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", pay(wrong, 4))
	compare := func() string {
		return x.call(t, x.finance, "/fiscal/cash/compare", fiscalBody{"lines": []any{
			fiscalBody{"reference": "SYNTHETIC-1371", "direction": "OUT", "amount_centavos": 1000}}}, 200, "", "")["items"].([]any)[0].(fiscalBody)["status"].(string)
	}
	if compare() != "READY" {
		t.Fatal("the current payment is not offered for the statement line")
	}
	// The old match belongs to the reversed payment.
	x.fiscalCash(t, 409, "CONFLICT", fiscalBody{"kind": "MATCH", "entry_id": wrong, "revision": 4, "original_id": first, "amount_centavos": 1000, "direction": "OUT", "reference": "SYNTHETIC-1371"})
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "MATCH", "entry_id": right, "revision": 2, "original_id": second, "amount_centavos": 1000, "direction": "OUT", "reference": "SYNTHETIC-1371"})
	month, _ := x.fiscalMonth(t)
	wantFields(t, x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""),
		fiscalBody{"inflow_centavos": "1000", "outflow_centavos": "2000", "payable_centavos": "1000", "unmatched": 0.0})
}

// BUC-FIS-138. One supplier transfer pays a purchase and two expenses.
func TestFiscalDividedTransaction(t *testing.T) {
	x := expenseSplitFixture(t)
	purchase := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "DIV-1", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 6000})
	freight := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 3000})
	other := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 5000})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 5000})
	part := func(entry string, revision, amount, total int, method string) fiscalBody {
		return fiscalBody{"kind": "SETTLE", "entry_id": entry, "revision": revision, "amount_centavos": amount, "transaction_centavos": total, "method": method, "reference": "SYNTHETIC-1381"}
	}
	first := fiscalCommand(t, part(purchase, 1, 6000, 10000, "TRANSFER"))
	x.call(t, x.finance, fiscalCashRecord, first, 200, "", "")
	if x.call(t, x.finance, fiscalCashRecord, first, 200, "", "")["replayed"] != true {
		t.Fatal("part was repeated")
	}
	first["transaction_centavos"] = 9999
	x.call(t, x.finance, fiscalCashRecord, first, 409, "OPERATION_ID_REUSED", "")
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(freight, 1, 3000, 9000, "TRANSFER"))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(freight, 1, 3000, 10000, "PIX"))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(sale, 1, 1000, 10000, "TRANSFER"))
	x.fiscalCash(t, 422, "VALIDATION_FAILED", part(freight, 1, 3000, 2999, "TRANSFER"))
	x.fiscalCash(t, 400, "MALFORMED", fiscalBody{"kind": "REVERSE", "entry_id": purchase, "revision": 2, "original_id": first["operation_id"], "transaction_centavos": 10000})
	null := part(freight, 1, 3000, 1, "TRANSFER")
	null["transaction_centavos"] = nil
	x.fiscalCash(t, 400, "MALFORMED", null)
	whole := part(freight, 1, 3000, 1, "TRANSFER")
	delete(whole, "transaction_centavos")
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", whole)
	second := x.fiscalCash(t, 200, "", part(freight, 1, 3000, 10000, "TRANSFER"))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(other, 1, 1001, 10000, "TRANSFER"))
	x.fiscalCash(t, 200, "", part(other, 1, 1000, 10000, "TRANSFER"))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(other, 2, 1, 10000, "TRANSFER"))

	// A reversal frees exactly its part.
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "REVERSE", "entry_id": freight, "revision": 2, "original_id": second})
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", part(other, 2, 3001, 10000, "TRANSFER"))
	last := x.fiscalCash(t, 200, "", part(other, 2, 3000, 10000, "TRANSFER"))
	history := x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": other}, 200, "", ""))["events"].([]any)
	wantFields(t, history[0].(fiscalBody), fiscalBody{"operation_id": last, "amount_centavos": 3000.0, "transaction_centavos": 10000.0})
	month, _ := x.fiscalMonth(t)
	feed := x.valid(t, "EnterpriseFiscalCashMovements", x.call(t, x.finance, "/fiscal/cash/movements", fiscalBody{"month": month}, 200, "", ""))
	wantFields(t, feed, fiscalBody{"outflow_centavos": "13000", "inflow_centavos": "3000", "net_centavos": "-10000", "unmatched": 3.0})
	wantFields(t, feed["items"].([]any)[0].(fiscalBody)["event"].(fiscalBody), fiscalBody{"transaction_centavos": 10000.0})

	// The statement shows one line for the whole transaction.
	review := x.call(t, x.finance, "/fiscal/cash/compare", fiscalBody{"lines": []any{
		fiscalBody{"reference": "SYNTHETIC-1381", "direction": "OUT", "amount_centavos": 10000}}}, 200, "", "")
	wantFields(t, review["items"].([]any)[0].(fiscalBody), fiscalBody{"status": "UNRESOLVED", "event": nil})
	match := fiscalBody{"kind": "MATCH", "entry_id": other, "revision": 3, "original_id": last, "amount_centavos": 3000, "direction": "OUT", "reference": "SYNTHETIC-1381"}
	x.fiscalCash(t, 409, "CONFLICT", match)
	match["amount_centavos"] = 10000
	x.fiscalCash(t, 200, "", match)
	wantFields(t, x.fiscalAccount(t, other), fiscalBody{"unmatched": 1.0, "paid_centavos": 4000.0})
}

// Six accounts want the same transaction. The sum never passes its amount.
func TestFiscalDividedTransactionRace(t *testing.T) {
	x := expenseSplitFixture(t)
	const total, share = 1000, 300
	var group sync.WaitGroup
	start, codes := make(chan struct{}), make(chan int, 6)
	for i := range 6 {
		entry := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": share})
		person := []matrixPerson{x.owner, x.finance}[i%2]
		body, err := json.Marshal(fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": entry, "revision": 1, "amount_centavos": share,
			"transaction_centavos": total, "method": "PIX", "reference": "SYNTHETIC-1389"}))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalCashRecord, bytes.NewReader(body))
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
	var paid int64
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT sum(amount_centavos) FROM org_fiscal_cash WHERE org_id=$1", x.scope.OrgID().String()).Scan(&paid); err != nil {
		t.Fatal(err)
	}
	if count[200] != 3 || count[409] != 3 || paid != 900 {
		t.Fatal("transaction exceeded", count, paid)
	}
}
