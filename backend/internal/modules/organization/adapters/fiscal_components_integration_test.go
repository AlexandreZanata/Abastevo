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

func allocation(t *testing.T, a, b string) fiscalBody {
	t.Helper()
	return fiscalCommand(t, fiscalBody{"kind": "ALLOCATE", "reference": "SYNTHETIC-2811", "method": "PIX", "direction": "IN", "revision": 1, "amount_centavos": 1520,
		"allocations": []fiscalBody{
			{"entry_id": a, "revision": 1, "principal_centavos": 1000, "interest_centavos": 50, "discount_centavos": 20, "fee_centavos": 10},
			{"entry_id": b, "revision": 1, "principal_centavos": 500, "interest_centavos": 0, "discount_centavos": 0, "fee_centavos": 0},
		}})
}

func TestFiscalAllocatedSettlement(t *testing.T) {
	x := expenseSplitFixture(t)
	month, _ := x.fiscalMonth(t)
	book := func(amount int) string {
		return x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": amount})
	}
	a, b := book(1000), book(500)
	cmd := allocation(t, a, b)
	bad := maps.Clone(cmd)
	bad["amount_centavos"] = 1521
	x.call(t, x.owner, fiscalCashRecord, bad, 400, "MALFORMED", "")
	x.call(t, x.as(t, "ADMIN", "ORG"), fiscalCashRecord, cmd, 403, "FORBIDDEN", "fin.payment.record")
	lines := cmd["allocations"].([]fiscalBody)
	lines[1]["revision"] = 2
	x.call(t, x.owner, fiscalCashRecord, cmd, 409, "CONFLICT", "")
	wantFields(t, x.fiscalAccount(t, a), fiscalBody{"revision": 1.0, "balance_centavos": 1000.0})
	lines[1]["revision"] = 1
	for _, replay := range []bool{false, true} {
		v := x.call(t, x.owner, fiscalCashRecord, cmd, 200, "", "")
		wantFields(t, v, fiscalBody{"operation_id": cmd["operation_id"], "replayed": replay})
	}
	lines[0]["interest_centavos"], lines[0]["fee_centavos"] = 51, 11
	x.call(t, x.owner, fiscalCashRecord, cmd, 409, "OPERATION_ID_REUSED", "")
	for _, id := range []string{a, b} {
		wantFields(t, x.fiscalAccount(t, id), fiscalBody{"revision": 2.0, "state": "SETTLED", "balance_centavos": 0.0})
	}
	read := func() fiscalBody {
		return x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""))
	}
	wantFields(t, read(), fiscalBody{"inflow_centavos": "1520", "net_centavos": "1520", "financial_income_centavos": "50", "financial_expense_centavos": "30", "unmatched": 2.0})
	history := x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": a}, 200, "", ""))
	event := history["events"].([]any)[0].(fiscalBody)
	wantFields(t, event, fiscalBody{"kind": "SETTLE", "principal_centavos": 1000.0, "amount_centavos": 1020.0, "transaction_centavos": 1520.0, "discount_centavos": 20.0, "fee_centavos": 10.0, "interest_centavos": 50.0})
	match := fiscalCommand(t, fiscalBody{"kind": "MATCH", "entry_id": a, "revision": 2, "amount_centavos": 1520, "original_id": event["operation_id"], "direction": "IN", "reference": "SYNTHETIC-2811"})
	x.call(t, x.finance, fiscalCashRecord, match, 200, "", "")
	x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, fiscalBody{"kind": "REVERSE", "entry_id": a, "revision": 3, "original_id": event["operation_id"]}), 200, "", "")
	wantFields(t, x.fiscalAccount(t, a), fiscalBody{"balance_centavos": 1000.0, "paid_centavos": 0.0})
	wantFields(t, read(), fiscalBody{"net_centavos": "500", "financial_income_centavos": "0", "financial_expense_centavos": "0"})
}

func TestFiscalReasonedWriteOff(t *testing.T) {
	x := expenseSplitFixture(t)
	month, _ := x.fiscalMonth(t)
	a := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 300})
	cmd := fiscalCommand(t, fiscalBody{"kind": "WRITE_OFF", "entry_id": a, "revision": 1, "amount_centavos": 300})
	x.call(t, x.finance, fiscalCashRecord, cmd, 400, "MALFORMED", "")
	cmd["write_off_reason"] = "FORGIVEN"
	for _, again := range []bool{false, true} {
		wantFields(t, x.call(t, x.finance, fiscalCashRecord, cmd, 200, "", ""), fiscalBody{"replayed": again})
	}
	wantFields(t, x.fiscalAccount(t, a), fiscalBody{"revision": 2.0, "balance_centavos": 0.0, "unmatched": 0.0})
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": a}), 409, "CONFLICT", "")
	view := x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", "")
	wantFields(t, view, fiscalBody{"financial_income_centavos": "300", "net_centavos": "0", "payable_centavos": "0"})
	x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, fiscalBody{"kind": "REVERSE", "entry_id": a, "revision": 2, "original_id": cmd["operation_id"]}), 200, "", "")
	wantFields(t, x.fiscalAccount(t, a), fiscalBody{"balance_centavos": 300.0, "unmatched": 0.0})
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": a}), 200, "", "")
}

func TestFiscalAllocationAndWriteOffRace(t *testing.T) {
	x := expenseSplitFixture(t)
	a := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 1000})
	b := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 500})
	commands := []fiscalBody{allocation(t, a, b), fiscalCommand(t, fiscalBody{"kind": "WRITE_OFF", "entry_id": b, "revision": 1, "amount_centavos": 500, "write_off_reason": "UNCOLLECTIBLE"})}
	var group sync.WaitGroup
	start := make(chan struct{})
	codes := make([]int, 2)
	for i, actor := range []matrixPerson{x.owner, x.finance} {
		data, err := json.Marshal(commands[i])
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalCashRecord, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.Header.Set("X-CSRF", actor.csrf)
		req.AddCookie(actor.cookie)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, req); codes[i] = w.Code })
	}
	close(start)
	group.Wait()
	if !(codes[0] == 200 && codes[1] == 409 || codes[0] == 409 && codes[1] == 200) {
		t.Fatal(codes)
	}
	var paid float64
	if codes[0] == 200 {
		paid = 1000
	}
	wantFields(t, x.fiscalAccount(t, a), fiscalBody{"paid_centavos": paid})
	wantFields(t, x.fiscalAccount(t, b), fiscalBody{"balance_centavos": 0.0})
}
