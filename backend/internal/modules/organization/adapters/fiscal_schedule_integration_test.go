//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

const (
	fiscalTerms    = "/fiscal/cash/terms"
	fiscalSchedule = "/fiscal/cash/schedule"
	fiscalAgenda   = "/fiscal/cash/agenda"
)

func TestFiscalScheduleCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	admin := x.as(t, "ADMIN", "ORG")
	x.call(t, admin, fiscalAgenda, obj{"period": "UNDATED"}, 403, "FORBIDDEN", "fin.payment.record")
	agenda := func(period string) obj {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalCashAgenda", x.call(t, x.finance, fiscalAgenda, obj{"period": period}, 200, "", ""))
	}
	if a := agenda("UNDATED"); len(a["items"].([]any)) != 0 || a["receivable_centavos"] != "0" || a["payable_centavos"] != "0" {
		t.Fatal("nonempty forecast")
	}
	entry, expense := onboardingID(t), onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": entry, "kind": "SERVICE", "amount_centavos": 10001}, 200, "", "")
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": expense, "kind": "EXPENSE", "amount_centavos": 501}, 200, "", "")
	terms := func() obj {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalCashTerms", x.call(t, x.finance, fiscalTerms, obj{"entry_id": entry}, 200, "", ""))
	}
	check := func(period, in, out string, n int) []any {
		t.Helper()
		a := agenda(period)
		if a["receivable_centavos"] != in || a["payable_centavos"] != out || len(a["items"].([]any)) != n || a["more"] != false || a["next_cursor"] != "" {
			t.Fatalf("unexpected forecast %#v", a)
		}
		return a["items"].([]any)
	}
	first := terms()
	today := first["today"].(string)
	var clock string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM-DD') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&clock); err != nil || today != clock {
		t.Fatal("organization day", err)
	}
	if first["schedule_revision"] != float64(0) || len(first["installments"].([]any)) != 0 {
		t.Fatal("initial terms")
	}
	for _, v := range check("UNDATED", "10001", "501", 2) {
		item := v.(obj)
		if item["number"] != float64(0) || item["due_date"] != "" || item["state"] != "UNDATED" {
			t.Fatal("phantom date")
		}
	}
	line := func(day string, n int) obj { return obj{"due_date": day, "amount_centavos": n} }
	plan := func(rev, srev int, lines ...obj) obj {
		if lines == nil {
			lines = []obj{}
		}
		return obj{"schema_version": 1, "revision": rev, "schedule_revision": srev, "operation_id": onboardingID(t), "entry_id": entry, "installments": lines}
	}
	const late = "2000-02-29"
	const future = "2099-12-31"
	initial := plan(1, 0, line(late, 3334), line(today, 3334), line(future, 3333))
	x.call(t, x.owner, fiscalTerms, obj{"entry_id": onboardingID(t)}, 404, "NOT_FOUND", "")
	x.call(t, x.finance, fiscalTerms, obj{"entry_id": entry, "cursor": ""}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalAgenda, obj{"period": "2027-13"}, 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, fiscalAgenda, obj{"period": "2099-12", "cursor": nil}, 400, "MALFORMED", "")
	x.call(t, admin, fiscalSchedule, initial, 403, "FORBIDDEN", "fin.payment.record")
	for _, bad := range []obj{
		plan(1, 0, line(late, 10002)), plan(1, 0, line(late, 10000)), plan(1, 0, line("2027-02-29", 10001)),
		plan(1, 0, line(late, 1), line(late, 10000)), plan(1, 0, line(future, 5000), line(today, 5001)), plan(1, -1, line(late, 10001)),
	} {
		x.call(t, x.finance, fiscalSchedule, bad, 422, "VALIDATION_FAILED", "")
	}
	for _, v := range []any{nil, []obj{{"DUE_DATE": today, "amount_centavos": 10001}}, []obj{{"due_date": today, "amount_centavos": nil}}, []obj{{"due_date": today, "amount_centavos": 10001, "memo": "extra"}}} {
		bad := maps.Clone(initial)
		bad["installments"] = v
		x.call(t, x.finance, fiscalSchedule, bad, 400, "MALFORMED", "")
	}
	bad := maps.Clone(initial)
	delete(bad, "schedule_revision")
	x.call(t, x.finance, fiscalSchedule, bad, 400, "MALFORMED", "")
	x.call(t, x.finance, fiscalSchedule, plan(1, 0), 409, "CONFLICT", "")
	record := func(c obj, replayed bool) {
		t.Helper()
		got := x.valid(t, "EnterpriseFiscalReceipt", x.call(t, x.finance, fiscalSchedule, c, 200, "", ""))
		if got["replayed"] != replayed || got["operation_id"] != c["operation_id"] {
			t.Fatal("receipt mismatch")
		}
	}
	record(initial, false)
	record(initial, true)
	bad = maps.Clone(initial)
	bad["installments"] = []obj{line(future, 10001)}
	x.call(t, x.finance, fiscalSchedule, bad, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, fiscalSchedule, plan(1, 0, line(future, 10001)), 409, "CONFLICT", "")
	same := maps.Clone(initial)
	same["operation_id"], same["schedule_revision"] = onboardingID(t), 1
	x.call(t, x.owner, fiscalSchedule, same, 409, "CONFLICT", "")
	if check("OVERDUE", "3334", "0", 1)[0].(obj)["state"] != "OVERDUE" || check(today[:7], "3334", "0", 1)[0].(obj)["state"] != "TODAY" || check("2099-12", "3333", "0", 1)[0].(obj)["state"] != "UPCOMING" {
		t.Fatal("date buckets")
	}
	check("UNDATED", "0", "501", 1)
	pay := obj{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "entry_id": entry, "kind": "SETTLE", "method": "PIX", "reference": "SYNTHETIC-TERM-01", "amount_centavos": 5000}
	x.call(t, x.owner, fiscalCashRecord, pay, 200, "", "")
	record(initial, true)
	x.call(t, x.owner, fiscalSchedule, plan(1, 1, line(future, 10001)), 409, "CONFLICT", "")
	check("OVERDUE", "0", "0", 0)
	check(today[:7], "1668", "0", 1)
	result := terms()
	rows := result["installments"].([]any)
	if result["schedule_revision"] != float64(1) || result["item"].(obj)["revision"] != float64(2) || rows[0].(obj)["state"] != "PAID" || rows[1].(obj)["paid_centavos"] != float64(1666) || rows[2].(obj)["balance_centavos"] != float64(3333) {
		t.Fatal("payment not allocated FIFO", rows)
	}
	x.call(t, x.owner, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": "REVERSE", "entry_id": entry, "revision": 2, "original_id": pay["operation_id"]}, 200, "", "")
	check("OVERDUE", "3334", "0", 1)
	pay["operation_id"], pay["reference"], pay["revision"] = onboardingID(t), "SYNTHETIC-TERM-02", 3
	x.call(t, x.owner, fiscalCashRecord, pay, 200, "", "")
	x.call(t, x.owner, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": "MATCH", "entry_id": entry, "revision": 4, "original_id": pay["operation_id"], "reference": pay["reference"], "direction": "IN", "amount_centavos": 5000}, 200, "", "")
	check(today[:7], "1668", "0", 1)
	record(plan(5, 1, line(late, 7000), line(future, 3001)), false)
	check("OVERDUE", "2000", "0", 1)
	check(today[:7], "0", "0", 0)
	record(plan(5, 2), false)
	if a := terms(); a["schedule_revision"] != float64(3) || len(a["installments"].([]any)) != 0 {
		t.Fatal("clear lost")
	}
	check("UNDATED", "5001", "501", 2)
	check("OVERDUE", "0", "0", 0)
	x.call(t, x.owner, fiscalSchedule, plan(5, 3), 409, "CONFLICT", "")
	record(plan(5, 3, line(future, 10001)), false)
	check("2099-12", "5001", "0", 1)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": entry}, 200, "", "")
	check("2099-12", "0", "0", 0)
	check("UNDATED", "0", "5501", 2)
	cancelled := terms()["installments"].([]any)[0].(obj)
	if cancelled["balance_centavos"] != float64(0) || cancelled["paid_centavos"] != float64(0) || cancelled["state"] != "CANCELLED" {
		t.Fatal("cancelled line still open")
	}
	x.call(t, x.owner, fiscalSchedule, plan(6, 4), 409, "CONFLICT", "")
	pay["operation_id"], pay["reference"], pay["revision"], pay["kind"] = onboardingID(t), "SYNTHETIC-TERM-03", 6, "REFUND"
	x.call(t, x.owner, fiscalCashRecord, pay, 200, "", "")
	check("UNDATED", "0", "501", 1)
	dueExpense := plan(1, 0, line(late, 501))
	dueExpense["entry_id"] = expense
	record(dueExpense, false)
	check("OVERDUE", "0", "501", 1)
	check("UNDATED", "0", "0", 0)
	if v := x.call(t, x.owner, "/lifecycle/open-items", obj{}, 200, "", ""); v["open_items"].(obj)["open_payables"] != float64(1) {
		t.Fatal("schedule changed closure")
	}
	x.call(t, x.owner, "/finance/periods/"+today[:7]+"/close", obj{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	record(dueExpense, true)
	change := plan(1, 1, line(today, 501))
	change["entry_id"] = expense
	x.call(t, x.finance, fiscalSchedule, change, 409, "PERIOD_LOCKED", "")
}

func TestFiscalScheduleConcurrentChange(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	id := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": id, "kind": "SERVICE", "amount_centavos": 101}, 200, "", "")
	start := make(chan struct{})
	var group sync.WaitGroup
	results := make([]int, 2)
	for i, actor := range []matrixPerson{x.owner, x.finance} {
		c := obj{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "schedule_revision": 0, "entry_id": id, "installments": []obj{{"due_date": []string{"2029-01-01", "2029-02-01"}[i], "amount_centavos": 101}}}
		data, _ := json.Marshal(c)
		req := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalSchedule, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.AddCookie(actor.cookie)
		req.Header.Set("X-CSRF", actor.csrf)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, req); results[i] = w.Code })
	}
	close(start)
	group.Wait()
	slices.Sort(results)
	if !slices.Equal(results, []int{200, 409}) {
		t.Fatalf("competing writers %v", results)
	}
	if v := x.call(t, x.owner, fiscalTerms, obj{"entry_id": id}, 200, "", ""); v["schedule_revision"] != float64(1) || v["item"].(obj)["revision"] != float64(1) {
		t.Fatal("wrong revisions")
	}
}

func TestFiscalScheduleSnapshotAcrossChanges(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	// One 60-line plan deliberately places a page boundary inside the account.
	entry := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": entry, "kind": "PURCHASE", "sku": "TEST", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 1830}, 200, "", "")
	lines := make([]obj, 60)
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range lines {
		lines[i] = obj{"due_date": start.AddDate(0, 0, i).Format(time.DateOnly), "amount_centavos": i + 1}
	}
	plan := obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": entry, "revision": 1, "schedule_revision": 0, "installments": lines}
	x.call(t, x.owner, fiscalSchedule, plan, 200, "", "")
	read := func(cursor string) obj {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalCashAgenda", x.call(t, x.owner, fiscalAgenda, obj{"period": "OVERDUE", "cursor": cursor}, 200, "", ""))
	}
	page := read("")
	cursor := page["next_cursor"].(string)
	if page["payable_centavos"] != "1830" || page["more"] != true || len(page["items"].([]any)) != 50 || cursor == "" {
		t.Fatal("missing first page or full totals")
	}
	x.call(t, x.finance, fiscalAgenda, obj{"period": "OVERDUE", "cursor": cursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalAgenda, obj{"period": "2000-02", "cursor": cursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalAgenda, obj{"period": "OVERDUE", "cursor": cursor + "x"}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashRead, obj{"month": "2000-01", "cursor": cursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": entry, "revision": 1, "kind": "SETTLE", "amount_centavos": 1330, "reference": "SYNTHETIC-TERM-04", "method": "TRANSFER"}, 200, "", "")
	after := read("")
	if after["payable_centavos"] != "500" || after["items"].([]any)[0].(obj)["balance_centavos"] != float64(48) || after["more"] != false {
		t.Fatal("incorrect partial payment", after)
	}
	plan["operation_id"], plan["revision"], plan["schedule_revision"], plan["installments"] = onboardingID(t), 2, 1, []obj{}
	x.call(t, x.owner, fiscalSchedule, plan, 200, "", "")
	if read("")["payable_centavos"] != "0" {
		t.Fatal("cleared plan still active")
	}
	last := read(cursor)
	if last["payable_centavos"] != "1830" || last["today"] != page["today"] || last["more"] != false || last["next_cursor"] != "" || len(last["items"].([]any)) != 10 {
		t.Fatal("lost frozen totals")
	}
	for i, v := range append(page["items"].([]any), last["items"].([]any)...) {
		row := v.(obj)
		if row["number"] != float64(i+1) || row["balance_centavos"] != float64(i+1) || row["direction"] != "OUT" || row["due_date"] != lines[i]["due_date"] {
			t.Fatal("snapshot changed", row)
		}
	}
}
