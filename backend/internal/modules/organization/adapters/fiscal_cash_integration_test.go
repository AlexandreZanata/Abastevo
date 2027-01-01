//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	fiscalCashRead    = "/fiscal/cash/read"
	fiscalCashHistory = "/fiscal/cash/history"
	fiscalCashRecord  = "/fiscal/cash/record"
	fiscalPost        = "/fiscal/entries/post"
)

func TestFiscalCashCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	admin := x.as(t, "ADMIN", "ORG")
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	cmd := func(kind string) obj { return obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind} }
	x.call(t, admin, fiscalCashRead, obj{"month": month}, 403, "FORBIDDEN", "fin.payment.record")
	read := func() obj {
		return x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, obj{"month": month}, 200, "", ""))
	}
	empty := read()
	if len(empty["items"].([]any)) != 0 || empty["net_centavos"] != "0" {
		t.Fatal("nonempty initial position")
	}
	service := cmd("SERVICE")
	service["amount_centavos"] = 12345
	x.call(t, x.owner, fiscalPost, service, 200, "", "")
	sale := service["operation_id"]
	expense := cmd("EXPENSE")
	expense["amount_centavos"] = 4000
	x.call(t, x.finance, fiscalPost, expense, 200, "", "")
	history := func(id any) obj {
		return x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.owner, fiscalCashHistory, obj{"entry_id": id}, 200, "", ""))
	}
	position := func(state string, rev, balance float64) {
		t.Helper()
		m := history(sale)["item"].(obj)
		if m["revision"] != rev || m["state"] != state || m["balance_centavos"] != balance {
			t.Fatalf("unexpected position %#v", m)
		}
	}
	x.call(t, x.finance, fiscalCashHistory, obj{"entry_id": onboardingID(t)}, 404, "NOT_FOUND", "")
	position("OPEN", 1, 12345)
	openPayables := func(want float64) {
		t.Helper()
		status := x.call(t, x.owner, "/lifecycle/open-items", obj{}, 200, "", "")
		if status["open_items"].(obj)["open_payables"] != want {
			t.Fatalf("open payables want %v, got %v", want, status["open_items"])
		}
	}
	openPayables(1)
	check := func(in, out, receive, pay string, unmatched float64) {
		t.Helper()
		v := read()
		if v["inflow_centavos"] != in || v["outflow_centavos"] != out || v["receivable_centavos"] != receive || v["payable_centavos"] != pay || v["unmatched"] != unmatched {
			t.Fatalf("incorrect totals %#v", v)
		}
	}
	check("0", "0", "12345", "4000", 0)
	first := cmd("SETTLE")
	first["amount_centavos"], first["method"], first["reference"], first["revision"], first["entry_id"] = 2345, "PIX", "SYNTHETIC-3001", 1, sale
	x.call(t, admin, fiscalCashRecord, first, 403, "FORBIDDEN", "fin.payment.record")
	book := func(c obj) obj { t.Helper(); return x.call(t, x.finance, fiscalCashRecord, c, 200, "", "") }
	book(first)
	if book(first)["replayed"] != true {
		t.Fatal("lost payment receipt")
	}
	change := maps.Clone(first)
	change["reference"] = "SYNTHETIC-3002"
	x.call(t, x.finance, fiscalCashRecord, change, 409, "OPERATION_ID_REUSED", "")
	change["operation_id"] = onboardingID(t)
	x.call(t, x.finance, fiscalCashRecord, change, 409, "CONFLICT", "")
	position("PARTIAL", 2, 10000)
	check("2345", "0", "10000", "4000", 1)
	match := cmd("MATCH")
	match["original_id"], match["entry_id"], match["revision"] = first["operation_id"], sale, 2
	match["amount_centavos"], match["direction"], match["reference"] = 2345, "IN", "SYNTHETIC-9999"
	x.call(t, x.finance, fiscalCashRecord, match, 409, "CONFLICT", "")
	match["reference"] = first["reference"]
	match["direction"] = "OUT"
	x.call(t, x.finance, fiscalCashRecord, match, 409, "CONFLICT", "")
	match["direction"] = "IN"
	cross := maps.Clone(match)
	cross["entry_id"], cross["revision"] = expense["operation_id"], 1
	x.call(t, x.finance, fiscalCashRecord, cross, 404, "NOT_FOUND", "")
	book(match)
	duplicate := maps.Clone(match)
	duplicate["operation_id"], duplicate["revision"] = onboardingID(t), 3
	x.call(t, x.finance, fiscalCashRecord, duplicate, 409, "CONFLICT", "")
	check("2345", "0", "10000", "4000", 0)
	events := history(sale)["events"].([]any)
	if len(events) != 2 || events[1].(obj)["matched"] != true {
		t.Fatal("missing match")
	}
	b, _ := json.Marshal(events)
	if bytes.Contains(b, []byte("SYNTHETIC")) || bytes.Contains(b, []byte("digest")) {
		t.Fatal("private reference exposed")
	}
	change["revision"] = 3
	change["amount_centavos"] = 10001
	x.call(t, x.finance, fiscalCashRecord, change, 409, "CONFLICT", "")
	change["amount_centavos"] = 10000
	book(change)
	position("SETTLED", 4, 0)
	pay := maps.Clone(first)
	pay["operation_id"], pay["entry_id"] = onboardingID(t), expense["operation_id"]
	x.call(t, x.finance, fiscalCashRecord, pay, 409, "BANK_REFERENCE_IN_USE", "")
	pay["reference"], pay["amount_centavos"] = "SYNTHETIC-3003", 4000
	book(pay)
	openPayables(0)
	check("12345", "4000", "0", "0", 2)
	correction := cmd("RETURN")
	correction["original_id"] = sale
	x.call(t, x.owner, fiscalPost, correction, 200, "", "")
	position("OVERPAID", 5, 12345)
	openPayables(1)
	check("12345", "4000", "0", "12345", 2)
	refund := maps.Clone(first)
	refund["kind"], refund["operation_id"], refund["amount_centavos"], refund["reference"], refund["revision"] = "REFUND", onboardingID(t), 12345, "SYNTHETIC-3004", 5
	book(refund)
	position("CANCELLED", 6, 0)
	openPayables(0)
	check("12345", "16345", "0", "0", 3)
	reversal := cmd("REVERSE")
	reversal["entry_id"], reversal["original_id"], reversal["revision"] = sale, refund["operation_id"], 6
	book(reversal)
	position("OVERPAID", 7, 12345)
	openPayables(1)
	check("24690", "16345", "0", "12345", 2)
	reversal["operation_id"], reversal["revision"] = onboardingID(t), 7
	x.call(t, x.finance, fiscalCashRecord, reversal, 409, "CONFLICT", "")
	x.call(t, x.owner, "/finance/periods/"+month+"/close", obj{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	if book(refund)["replayed"] != true {
		t.Fatal("period closure hid posted refund")
	}
	refund["operation_id"], refund["reference"], refund["revision"] = onboardingID(t), "SYNTHETIC-3005", 7
	x.call(t, x.finance, fiscalCashRecord, refund, 409, "PERIOD_LOCKED", "")
	m := x.call(t, x.finance, "/fiscal/report/read", obj{"month": month}, 200, "", "")
	if m["result_centavos"] != "-4000" || m["entries"] != float64(3) {
		t.Fatal("cash changed operating results", m)
	}
}

func TestFiscalCashCompetingSettlements(t *testing.T) {
	x := expenseSplitFixture(t)
	id := onboardingID(t)
	x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": id, "kind": "SERVICE", "amount_centavos": 100}, 200, "", "")
	statuses := make(chan int, 2)
	start := make(chan struct{})
	var group sync.WaitGroup
	for i, actor := range []matrixPerson{x.owner, x.finance} {
		v := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": id, "revision": 1, "kind": "SETTLE", "method": "PIX", "reference": strings.Repeat("X", 8+i), "amount_centavos": 100}
		data, _ := json.Marshal(v)
		req := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalCashRecord, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.AddCookie(actor.cookie)
		req.Header.Set("X-CSRF", actor.csrf)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, req); statuses <- w.Code })
	}
	close(start)
	group.Wait()
	close(statuses)
	counts := map[int]int{}
	for s := range statuses {
		counts[s]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatal("two obligations claimed the same balance", counts)
	}
}

func TestFiscalCashWatermarkAcrossReceipts(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal(err)
	}
	purchase := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"operation_id": purchase, "schema_version": 1, "kind": "PURCHASE", "sku": "FIRST", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100}, 200, "", "")
	for range 50 {
		x.call(t, x.finance, fiscalPost, obj{"operation_id": onboardingID(t), "schema_version": 1, "kind": "SERVICE", "amount_centavos": 200}, 200, "", "")
	}
	var initial string
	settle := func(rev int) {
		t.Helper()
		id := onboardingID(t)
		if rev == 1 {
			initial = id
		}
		x.call(t, x.finance, fiscalCashRecord, obj{"schema_version": 1, "operation_id": id, "entry_id": purchase, "revision": rev, "kind": "SETTLE", "amount_centavos": 1, "method": "TRANSFER", "reference": strings.ToUpper(id)}, 200, "", "")
	}
	for rev := 1; rev <= 51; rev++ {
		settle(rev)
	}
	read := func(cursor string) obj {
		return x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.owner, fiscalCashRead, obj{"month": month, "cursor": cursor}, 200, "", ""))
	}
	history := func(cursor string) obj {
		return x.valid(t, "EnterpriseFiscalCashHistory", x.call(t, x.owner, fiscalCashHistory, obj{"entry_id": purchase, "cursor": cursor}, 200, "", ""))
	}
	list, events := read(""), history("")
	if list["receivable_centavos"] != "10000" || list["payable_centavos"] != "49" || list["unmatched"] != float64(51) || list["outflow_centavos"] != "51" || list["net_centavos"] != "-51" || list["more"] != true || len(list["items"].([]any)) != 50 || events["more"] != true || len(events["events"].([]any)) != 50 {
		t.Fatal("page boundaries or monthly totals wrong")
	}
	lcursor, hcursor := list["next_cursor"].(string), events["next_cursor"].(string)
	x.call(t, x.finance, fiscalCashRead, obj{"month": month, "cursor": lcursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashRead, obj{"month": "2000-01", "cursor": lcursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashHistory, obj{"entry_id": purchase, "cursor": lcursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashHistory, obj{"entry_id": onboardingID(t), "cursor": hcursor}, 400, "MALFORMED", "")
	settle(52)
	x.call(t, x.owner, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": purchase, "revision": 53, "kind": "REVERSE", "original_id": initial}, 200, "", "")
	last := read(lcursor)
	if last["more"] != false || last["next_cursor"] != "" || len(last["items"].([]any)) != 1 || last["items"].([]any)[0].(obj)["entry_id"] != purchase ||
		last["outflow_centavos"] != "51" || last["inflow_centavos"] != "0" || last["payable_centavos"] != "49" || last["receivable_centavos"] != "10000" || last["unmatched"] != float64(51) {
		t.Fatal("month drifted across pages")
	}
	end := history(hcursor)
	if end["more"] != false || len(end["events"].([]any)) != 1 || end["events"].([]any)[0].(obj)["operation_id"] != initial ||
		end["events"].([]any)[0].(obj)["reversed"] != false || end["item"].(obj)["revision"] != float64(52) {
		t.Fatal("history leaked a later reversal")
	}
	current := read("")
	if current["outflow_centavos"] != "52" || current["inflow_centavos"] != "1" || current["net_centavos"] != "-51" || current["payable_centavos"] != "49" {
		t.Fatal("fresh flows missing")
	}
}

func TestFiscalCashRejectsClockRegression(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	entry, correction := onboardingID(t), onboardingID(t)
	org := x.scope.OrgID().String()
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": entry, "kind": "SERVICE", "amount_centavos": 123}, 200, "", "")
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": correction, "kind": "RETURN", "original_id": entry}, 200, "", "")
	// Move a committed correction ahead of the DB clock to simulate failover.
	n, err := x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_entries SET recorded_at=recorded_at+interval '1 day',
		reporting_day=((recorded_at+interval '1 day') AT TIME ZONE reporting_zone)::date
		WHERE org_id=$1 AND operation_id=$2`, org, correction)
	if err != nil || n.RowsAffected() != 1 {
		t.Fatal("correction fixture", err)
	}
	cmd := obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": entry, "kind": "SETTLE", "revision": 1, "method": "CASH", "amount_centavos": 123, "reference": "TEST-FAILOVER"}
	x.call(t, x.owner, fiscalCashRecord, cmd, 503, "UNAVAILABLE", "")
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": "EXPENSE", "amount_centavos": 500}, 503, "UNAVAILABLE", "")
	v := x.call(t, x.owner, fiscalCashHistory, obj{"entry_id": entry}, 200, "", "")
	if v["item"].(obj)["state"] != "CANCELLED" || len(v["events"].([]any)) != 0 {
		t.Fatal("clock regression hid a correction")
	}
}

// A month with an opening balance, more than one page and a payment with
// interest carries every total to its second page.
func TestFiscalCashPagesWithOpeningAndInterest(t *testing.T) {
	x := expenseSplitFixture(t)
	month, _ := x.fiscalMonth(t)
	x.fiscalEntry(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 2500000})
	var paid string
	for range 51 {
		paid = x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 185000})
	}
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "ALLOCATE", "reference": "SYNTHETIC-3001", "method": "PIX", "direction": "IN", "revision": 1, "amount_centavos": 186500,
		"allocations": []fiscalBody{{"entry_id": paid, "revision": 1, "principal_centavos": 185000, "interest_centavos": 1850, "discount_centavos": 0, "fee_centavos": 350}}})
	totals := fiscalBody{"receivable_centavos": "9250000", "inflow_centavos": "186500", "financial_income_centavos": "1850", "financial_expense_centavos": "350"}
	cursor, seen := "", 0
	for _, more := range []bool{true, false} {
		page := x.valid(t, "EnterpriseFiscalCashOverview", x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month, "cursor": cursor}, 200, "", ""))
		totals["more"] = more
		wantFields(t, page, totals)
		if balance := page["balance"].(fiscalBody); balance["opening_centavos"] != 2500000.0 || balance["closing_centavos"] != "2686500" {
			t.Fatal("balance changed between pages", balance)
		}
		cursor, seen = page["next_cursor"].(string), seen+len(page["items"].([]any))
	}
	if seen != 51 {
		t.Fatal("accounts", seen)
	}
}
