//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// advanceState drives the advances of one company as a finance person that is
// neither the owner nor the employee who receives the money.
type advanceState struct {
	expenseState
	router         chi.Router
	owner, finance matrixPerson
	org, base      string
}

func advanceHTTP(t *testing.T) advanceState {
	t.Helper()
	expenses, router, owner := budgetHTTP(t)
	x := advanceState{expenseState: expenses, router: router, owner: owner, org: expenses.scope.OrgID().String()}
	x.base = "/v1/orgs/" + x.org
	x.finance = matrixNewPerson(t, x.deviceFixtureState, router)
	matrixAssign(t, x.deviceFixtureState, x.finance, "FINANCE", "ORG", "ACTIVE")
	return x
}

func (x advanceState) ask(t *testing.T, who matrixPerson, path string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	permission := ""
	if code == "FORBIDDEN" {
		permission = "fin.payment.record"
	}
	return matrixCall(t, x.deviceFixtureState, x.router, who, x.base+path, body, status, code, permission, nil)
}

func advanceCommand(t *testing.T, revision int, fields map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}
	if revision > 0 {
		body["revision"] = revision
	}
	for key, value := range fields {
		body[key] = value
	}
	return body
}

// refusesDay sends an entry that is right except for its day (B-BR-EMP-846).
func (x advanceState) refusesDay(t *testing.T, path string, body map[string]any, detail string) {
	t.Helper()
	matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+path, body, 422, "VALIDATION_FAILED", detail, nil)
}

func (x advanceState) today(t *testing.T) string {
	t.Helper()
	return x.value(t, `SELECT timezone(time_zone,clock_timestamp())::date::text FROM organizations WHERE org_id=$1`)
}

func (x advanceState) value(t *testing.T, sql string, more ...any) (out string) {
	t.Helper()
	if err := x.f.Admin.QueryRow(t.Context(), sql, append([]any{x.org}, more...)...).Scan(&out); err != nil {
		t.Fatal(sql, err)
	}
	return out
}

func (x advanceState) giving(t *testing.T, employee, amount string) map[string]any {
	t.Helper()
	return advanceCommand(t, 0, map[string]any{"employee_id": employee, "amount_centavos": amount, "given_on": x.today(t), "method": "PIX", "reason": "Synthetic trip"})
}

func (x advanceState) give(t *testing.T, employee, amount string) string {
	t.Helper()
	body := x.giving(t, employee, amount)
	got := x.ask(t, x.finance, "/advances/give", body, 200, "")
	if got["advance_id"] != body["operation_id"] || got["entry_id"] != body["operation_id"] || got["revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("advance not given", got)
	}
	return got["advance_id"].(string)
}

// cost stores one direct cost of the driver and approves it when asked.
func (x advanceState) cost(t *testing.T, payer, amount string, approved bool) string {
	t.Helper()
	op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["payer"], p["paid_total"], p["company_amount"] = payer, amount, amount
	})
	ack, err := x.processDirect(t, x.syncFixtureState, op)
	x.directAccepted(t, op, ack, err)
	id := op.Snapshot().Entity.ID
	if approved {
		for revision, decision := range []string{"OPEN", "APPROVE"} {
			x.ask(t, x.owner, "/expenses/"+id+"/review/decide", advanceCommand(t, revision+1, map[string]any{"decision": decision}), 200, "")
		}
	}
	return id
}

func (x advanceState) settling(t *testing.T, revision int, cost string, costRevision int, amount string) map[string]any {
	t.Helper()
	return advanceCommand(t, revision, map[string]any{"expense_id": cost, "expense_revision": costRevision, "amount_centavos": amount})
}

func (x advanceState) undoing(t *testing.T, revision int, entry string) map[string]any {
	t.Helper()
	return advanceCommand(t, revision, map[string]any{"entry_id": entry, "reason": "Synthetic mistake"})
}

// holds proves the exact balance of one advance, that its entries add up to it
// and that the list and the database say the same.
func (x advanceState) holds(t *testing.T, id, state string, revision int, given, settled, returned, open int64) map[string]any {
	t.Helper()
	view := x.ask(t, x.finance, "/advances/"+id+"/read", map[string]any{}, 200, "")
	text := func(n int64) string { return strconv.FormatInt(n, 10) }
	if view["state"] != state || view["revision"] != float64(revision) || view["given_centavos"] != text(given) || view["settled_centavos"] != text(settled) ||
		view["returned_centavos"] != text(returned) || view["open_centavos"] != text(open) || given != settled+returned+open {
		t.Fatal("balance", view)
	}
	parts := map[string]int64{}
	entries := view["entries"].([]any)
	for _, raw := range entries {
		e := raw.(map[string]any)
		amount, err := strconv.ParseInt(e["amount_centavos"].(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if e["kind"] == "REVERSAL" {
			amount = -amount
		}
		parts[e["part"].(string)] += amount
	}
	if len(entries) != revision || parts["GIVEN"] != given || parts["SETTLEMENT"] != settled || parts["RETURN"] != returned {
		t.Fatal("entries do not add up", parts, view)
	}
	for _, raw := range x.ask(t, x.finance, "/advances/list", map[string]any{"history": true}, 200, "")["items"].([]any) {
		if item := raw.(map[string]any); item["advance_id"] == id {
			if item["open_centavos"] != text(open) || item["state"] != state || item["entries"] != nil {
				t.Fatal("listed balance", item)
			}
			return view
		}
	}
	t.Fatal("advance is not in the history")
	return nil
}

// BUC-EMP-398, BUC-EMP-399, B-BR-EMP-770..775 and 777.
func TestAdvanceIsSettledReturnedAndReversedOnce(t *testing.T) {
	x := advanceHTTP(t)
	driver := x.person.employee
	auditor := matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, auditor, "AUDITOR", "ORG", "ACTIVE")

	// Nothing invalid is stored: matrixCall compares the whole private state.
	for name, change := range map[string]map[string]any{
		"zero":             {"amount_centavos": "0"},
		"decimal":          {"amount_centavos": "10.50"},
		"tomorrow":         {"given_on": time.Now().AddDate(0, 0, 3).Format(time.DateOnly)},
		"unknown means":    {"method": "CHEQUE"},
		"no reason":        {"reason": ""},
		"unknown employee": {"employee_id": onboardingID(t)},
	} {
		t.Run(name, func(t *testing.T) {
			body := x.giving(t, driver, "50000")
			for key, value := range change {
				body[key] = value
			}
			if name == "tomorrow" {
				x.refusesDay(t, "/advances/give", body, "given_on:AFTER_TODAY")
				return
			}
			x.ask(t, x.finance, "/advances/give", body, 422, "VALIDATION_FAILED")
		})
	}
	x.ask(t, auditor, "/advances/give", x.giving(t, driver, "50000"), 403, "FORBIDDEN")
	x.ask(t, auditor, "/advances/list", map[string]any{}, 403, "FORBIDDEN")
	x.ask(t, x.finance, "/advances/list", map[string]any{"state": "OPEN"}, 400, "MALFORMED")

	given := x.giving(t, driver, "50000")
	x.ask(t, x.finance, "/advances/give", given, 200, "")
	if got := x.ask(t, x.finance, "/advances/give", given, 200, ""); got["replayed"] != true || got["revision"] != float64(1) {
		t.Fatal("replayed giving", got)
	}
	given["amount_centavos"] = "49999"
	x.ask(t, x.finance, "/advances/give", given, 409, "OPERATION_ID_REUSED")
	id := given["operation_id"].(string)
	path := "/advances/" + id
	if view := x.holds(t, id, "PAID", 1, 50000, 0, 0, 50000); len(view["costs"].([]any)) != 0 || view["more_costs"] != false {
		t.Fatal("costs before any approval", view)
	}
	x.ask(t, auditor, path+"/read", map[string]any{}, 403, "FORBIDDEN")
	x.ask(t, x.finance, "/advances/"+onboardingID(t)+"/read", map[string]any{}, 404, "NOT_FOUND")

	toll, parking := x.cost(t, "EMPLOYEE", "3250", true), x.cost(t, "EMPLOYEE", "18000", true)
	pending, company := x.cost(t, "EMPLOYEE", "4100", false), x.cost(t, "COMPANY", "5200", true)
	offered := map[string]string{}
	for _, raw := range x.holds(t, id, "PAID", 1, 50000, 0, 0, 50000)["costs"].([]any) {
		c := raw.(map[string]any)
		offered[c["expense_id"].(string)] = c["remaining_centavos"].(string)
	}
	if len(offered) != 2 || offered[toll] != "3250" || offered[parking] != "18000" {
		t.Fatal("costs to settle", offered)
	}
	for name, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"more than the cost":    {x.settling(t, 1, toll, 1, "3251"), 422, "VALIDATION_FAILED"},
		"nothing":               {x.settling(t, 1, toll, 1, "0"), 422, "VALIDATION_FAILED"},
		"pending cost":          {x.settling(t, 1, pending, 1, "4100"), 422, "VALIDATION_FAILED"},
		"cost of the company":   {x.settling(t, 1, company, 1, "5200"), 422, "VALIDATION_FAILED"},
		"unknown cost":          {x.settling(t, 1, onboardingID(t), 1, "1"), 422, "VALIDATION_FAILED"},
		"another revision":      {x.settling(t, 2, toll, 1, "3250"), 409, "CONFLICT"},
		"another cost revision": {x.settling(t, 1, toll, 2, "3250"), 409, "CONFLICT"},
	} {
		t.Run(name, func(t *testing.T) { x.ask(t, x.finance, path+"/settle", c.body, c.status, c.code) })
	}
	x.ask(t, auditor, path+"/settle", x.settling(t, 1, toll, 1, "3250"), 403, "FORBIDDEN")

	settle := x.settling(t, 1, toll, 1, "3250")
	for _, replayed := range []bool{false, true} {
		if got := x.ask(t, x.finance, path+"/settle", settle, 200, ""); got["revision"] != float64(2) || got["replayed"] != replayed || got["entry_id"] != settle["operation_id"] {
			t.Fatal("settlement", got)
		}
	}
	settle["amount_centavos"] = "3249"
	x.ask(t, x.finance, path+"/settle", settle, 409, "OPERATION_ID_REUSED")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 2, 50000, 3250, 0, 46750)
	// It is the payment of the reimbursement, counted once.
	paid := x.ask(t, x.finance, "/reimbursements/"+toll+"/read", map[string]any{}, 200, "")
	entry := paid["entries"].([]any)[0].(map[string]any)
	if paid["state"] != "SETTLED" || paid["paid_centavos"] != "3250" || len(paid["entries"].([]any)) != 1 || entry["advance_id"] != id || entry["method"] != "OTHER" || entry["entry_id"] != settle["operation_id"] {
		t.Fatal("reimbursement of the settlement", paid)
	}

	// Part of a cost by the advance and the rest by an ordinary payment.
	part := x.settling(t, 2, parking, 1, "10000")
	x.ask(t, x.finance, path+"/settle", part, 200, "")
	x.ask(t, x.finance, "/reimbursements/"+parking+"/pay", advanceCommand(t, 2, map[string]any{"amount_centavos": "8000", "paid_on": x.today(t), "method": "TRANSFER"}), 200, "")
	x.ask(t, x.finance, path+"/settle", x.settling(t, 3, parking, 3, "1"), 422, "VALIDATION_FAILED")
	if view := x.holds(t, id, "PARTIALLY_ACCOUNTED", 3, 50000, 13250, 0, 36750); len(view["costs"].([]any)) != 0 {
		t.Fatal("a settled cost is offered", view)
	}

	back := func(revision int, amount, day string) map[string]any {
		return advanceCommand(t, revision, map[string]any{"amount_centavos": amount, "returned_on": day, "method": "CASH"})
	}
	today := x.today(t)
	x.ask(t, x.finance, path+"/return", back(3, "36751", today), 422, "VALIDATION_FAILED")
	x.refusesDay(t, path+"/return", back(3, "36750", "2001-01-01"), "returned_on:TOO_EARLY")
	x.ask(t, x.finance, path+"/return", back(2, "36750", today), 409, "CONFLICT")
	returned := back(3, "36750", today)
	x.ask(t, x.finance, path+"/return", returned, 200, "")
	x.holds(t, id, "ACCOUNTED", 4, 50000, 13250, 36750, 0)
	if got := x.ask(t, x.finance, "/advances/list", map[string]any{}, 200, ""); len(got["items"].([]any)) != 0 || got["open_centavos"] != "0" || got["open_records"] != float64(0) {
		t.Fatal("an accounted advance is still open", got)
	}

	// Each entry is undone once. The giving waits until nothing uses it.
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 4, id), 409, "CONFLICT")
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 4, onboardingID(t)), 404, "NOT_FOUND")
	silent := x.undoing(t, 4, returned["operation_id"].(string))
	silent["reason"] = ""
	x.ask(t, x.finance, path+"/reverse", silent, 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 4, returned["operation_id"].(string)), 200, "")
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 5, returned["operation_id"].(string)), 409, "CONFLICT")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 5, 50000, 13250, 0, 36750)
	// The reimbursement route, the only one an older release knows, reopens it.
	tollEntry := settle["operation_id"].(string)
	x.ask(t, x.finance, "/reimbursements/"+toll+"/reverse", advanceCommand(t, 2, map[string]any{"entry_id": tollEntry, "reason": "Synthetic wrong toll"}), 200, "")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 6, 50000, 10000, 0, 40000)
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 6, tollEntry), 409, "CONFLICT")
	undo := x.undoing(t, 6, part["operation_id"].(string))
	for _, replayed := range []bool{false, true} {
		if got := x.ask(t, x.finance, path+"/reverse", undo, 200, ""); got["revision"] != float64(7) || got["replayed"] != replayed {
			t.Fatal("reversed settlement", got)
		}
	}
	x.holds(t, id, "PAID", 7, 50000, 0, 0, 50000)
	if owed := x.ask(t, x.finance, "/reimbursements/"+parking+"/read", map[string]any{}, 200, ""); owed["state"] != "PARTIALLY_SETTLED" || owed["paid_centavos"] != "8000" || owed["entries"].([]any)[2].(map[string]any)["advance_id"] != id {
		t.Fatal("reimbursement after the reversal", owed)
	}
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 7, id), 200, "")
	x.holds(t, id, "CANCELLED", 8, 0, 0, 0, 0)
	x.ask(t, x.finance, path+"/settle", x.settling(t, 8, toll, 3, "1"), 422, "VALIDATION_FAILED")

	// The trail and the notices carry no amount and no text.
	if leaks := x.value(t, `SELECT count(*)::text FROM org_audit_events a WHERE a.org_id=$1 AND a.target_type IN('expense.advance','expense.reimbursement') AND to_jsonb(a)::text ~ '[^0-9a-f.-](50000|36750|10000|3250)[^0-9a-f.-]|Synthetic'`); leaks != "0" {
		t.Fatal("amount or text in the audit log", leaks)
	}
	if got := x.value(t, `SELECT string_agg(action||':'||COALESCE(reason_code,'')||':'||n,' ' ORDER BY action,reason_code) FROM (SELECT action,NULLIF(reason_code,'') AS reason_code,count(*) AS n FROM org_audit_events
	 WHERE org_id=$1 AND target_type IN('expense.advance','expense.reimbursement') GROUP BY 1,2) v`); got != "expense.advance.given::1 expense.advance.return::1 expense.advance.reversal::2 expense.reimbursement.payment:advance:2 expense.reimbursement.payment::1 expense.reimbursement.reversal:advance:1 expense.reimbursement.reversal::1" {
		t.Fatal("audit", got)
	}
	if got := x.value(t, `SELECT string_agg(change||' '||n,' ' ORDER BY change) FROM (SELECT params->>'change' AS change,count(*) AS n FROM org_notification_requests WHERE org_id=$1 AND kind='exp.advance.changed' AND params-'change'='{}'::jsonb GROUP BY 1) v`); got != "GIVEN 1 RETURN 1 REVERSAL 3 SETTLEMENT 2" {
		t.Fatal("notices", got)
	}
	// Referencing proposal tables prevent isolated TRUNCATE before the row owner's immutable trigger runs.
	if _, err := x.f.Admin.Exec(t.Context(), "TRUNCATE org_advance_entries"); err == nil || !strings.Contains(err.Error(), "0A000") {
		t.Fatal("advance history is no longer referenced", err)
	}
	for _, statement := range []string{`UPDATE org_advance_entries SET amount_centavos=1`, `DELETE FROM org_advance_entries`, `TRUNCATE org_advance_entries,org_advance_proposals,org_advance_proposal_decisions`} {
		if _, err := x.f.Admin.Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "55000") {
			t.Fatal("history changed", statement, err)
		}
	}
	// Another company sees none of it.
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, scopeFor(t, onboardingID(t)), func(tx pgx.Tx) error {
		var seen int
		if err := tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_advance_entries)+(SELECT count(*) FROM org_advances)+(SELECT count(*) FROM org_advance_movements)`).Scan(&seen); err != nil || seen != 0 {
			t.Error("another company reads advances", seen, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// race posts the bodies at the same time and returns the sorted answers.
func (x advanceState) race(t *testing.T, posts map[string]map[string]any) map[string]int {
	t.Helper()
	var group sync.WaitGroup
	var lock sync.Mutex
	statuses := map[string]int{}
	start := make(chan struct{})
	for path, body := range posts {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", x.finance.csrf)
		r.AddCookie(x.finance.cookie)
		group.Go(func() {
			<-start
			w := httptest.NewRecorder()
			x.router.ServeHTTP(w, r)
			lock.Lock()
			defer lock.Unlock()
			statuses[path] = w.Code
		})
	}
	close(start)
	group.Wait()
	return statuses
}

// B-BR-EMP-772. Two settlements of one cost by two advances, and a settlement
// against an ordinary payment: the cost is paid once and one command conflicts.
func TestConcurrentSettlementsPayACostOnce(t *testing.T) {
	x := advanceHTTP(t)
	driver := x.person.employee
	first, second := x.give(t, driver, "9000"), x.give(t, driver, "7000")
	toll := x.cost(t, "EMPLOYEE", "6000", true)
	got := x.race(t, map[string]map[string]any{"/advances/" + first + "/settle": x.settling(t, 1, toll, 1, "6000"), "/advances/" + second + "/settle": x.settling(t, 1, toll, 1, "6000")})
	if a, b := got["/advances/"+first+"/settle"], got["/advances/"+second+"/settle"]; a+b != 200+409 {
		t.Fatal("two advances paid one cost", got)
	}
	if sum := x.value(t, `SELECT sum(settled_centavos)||' '||sum(open_centavos)||' '||(SELECT paid_centavos FROM org_reimbursements r WHERE (r.org_id,r.expense_id)=($1,$2)) FROM org_advances WHERE org_id=$1`, toll); sum != "6000 10000 6000" {
		t.Fatal("balances", sum)
	}
	open, revision := first, 1
	if got["/advances/"+first+"/settle"] == 200 {
		revision = 2
	}
	parking := x.cost(t, "EMPLOYEE", "2500", true)
	got = x.race(t, map[string]map[string]any{"/advances/" + open + "/settle": x.settling(t, revision, parking, 1, "2500"),
		"/reimbursements/" + parking + "/pay": advanceCommand(t, 1, map[string]any{"amount_centavos": "2500", "paid_on": x.today(t), "method": "PIX"})})
	if a, b := got["/advances/"+open+"/settle"], got["/reimbursements/"+parking+"/pay"]; a+b != 200+409 {
		t.Fatal("a cost was paid twice", got)
	}
	// Two costs compete for one remaining balance.
	small := x.give(t, driver, "1000")
	left, right := x.cost(t, "EMPLOYEE", "900", true), x.cost(t, "EMPLOYEE", "800", true)
	bodies := []map[string]any{x.settling(t, 1, left, 1, "900"), x.settling(t, 1, right, 1, "800")}
	var group sync.WaitGroup
	statuses := make([]int, 2)
	for i, body := range bodies {
		group.Go(func() {
			for _, status := range x.race(t, map[string]map[string]any{"/advances/" + small + "/settle": body}) {
				statuses[i] = status
			}
		})
	}
	group.Wait()
	if statuses[0]+statuses[1] != 200+409 {
		t.Fatal("two costs used one balance", statuses)
	}
	if bad := x.value(t, `SELECT count(*)::text FROM org_advances WHERE org_id=$1 AND (open_centavos<0 OR given_centavos<>settled_centavos+returned_centavos+open_centavos)`); bad != "0" {
		t.Fatal("broken balances", bad)
	}
}

// B-BR-EMP-776, 778: the employee follows the own advances and never records
// one, whatever role they hold; the database agrees without the application.
func TestAdvanceOfTheEmployeeItself(t *testing.T) {
	x := advanceHTTP(t)
	driver := incidentLogin(t, x.syncFixtureState.person, x.router)
	id := x.give(t, driver.employee, "12000")
	x.give(t, x.owner.employee, "777")
	toll := x.cost(t, "EMPLOYEE", "2300", true)
	x.ask(t, x.finance, "/advances/"+id+"/settle", x.settling(t, 1, toll, 1, "2300"), 200, "")
	mine := x.ask(t, driver, "/advances/mine/list", map[string]any{}, 200, "")
	items := mine["items"].([]any)
	if len(items) != 1 || mine["open_centavos"] != "9700" || mine["open_records"] != float64(1) {
		t.Fatal("own advances", mine)
	}
	own := items[0].(map[string]any)
	entries := own["entries"].([]any)
	if own["advance_id"] != id || own["open_centavos"] != "9700" || own["employee_open_centavos"] != "9700" || len(entries) != 2 || entries[0].(map[string]any)["note"] != "Synthetic trip" ||
		entries[1].(map[string]any)["expense_id"] != toll || entries[1].(map[string]any)["category"] != "TOLL" || entries[1].(map[string]any)["method"] != nil {
		t.Fatal("own advance", own)
	}
	x.ask(t, driver, "/advances/"+id+"/read", map[string]any{}, 403, "FORBIDDEN")
	matrixAssign(t, x.deviceFixtureState, driver, "FINANCE", "ORG", "ACTIVE")
	x.ask(t, driver, "/advances/give", x.giving(t, driver.employee, "100"), 409, "SELF_APPROVAL")
	x.ask(t, driver, "/advances/"+id+"/return", advanceCommand(t, 2, map[string]any{"amount_centavos": "100", "returned_on": x.today(t), "method": "CASH"}), 409, "SELF_APPROVAL")
	x.ask(t, driver, "/advances/"+id+"/reverse", x.undoing(t, 2, entries[1].(map[string]any)["entry_id"].(string)), 409, "SELF_APPROVAL")
	parking := x.cost(t, "EMPLOYEE", "1900", true)
	x.ask(t, driver, "/advances/"+id+"/settle", x.settling(t, 2, parking, 1, "1900"), 409, "SELF_APPROVAL")

	// Somebody else's advance never settles this employee's cost.
	foreign := x.value(t, `SELECT advance_id::text FROM org_advances WHERE org_id=$1 AND given_centavos=777`)
	x.ask(t, x.finance, "/advances/"+foreign+"/settle", x.settling(t, 1, parking, 1, "777"), 422, "VALIDATION_FAILED")

	insert := func(actor matrixPerson, action, target, columns, values string, args ...any) error {
		t.Helper()
		tx, err := x.f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		operation := onboardingID(t)
		if target == "" {
			target = operation
		}
		if _, err = tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.org); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,$4,'expense.advance',$5,repeat('a',64))`, x.org, operation, actor.account, action, target); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(t.Context(), `INSERT INTO org_advance_entries(org_id,id,advance_id,actor_membership_id,note,`+columns+`) VALUES($1,$2,$3,$4,'Synthetic',`+values+`)`, append([]any{x.org, operation, target, actor.member}, args...)...)
		return err
	}
	const givenColumns = "kind,method,happened_on,employee_id,amount_centavos"
	const returnColumns = "kind,method,happened_on,amount_centavos"
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"own giving":              {insert(driver, "expense.advance.given", "", givenColumns, `'GIVEN','PIX',current_date-1,$5,100`, driver.employee), "beneficiary"},
		"own return":              {insert(driver, "expense.advance.return", id, returnColumns, `'RETURN','PIX',current_date,100`), "beneficiary"},
		"above the open amount":   {insert(x.finance, "expense.advance.return", id, returnColumns, `'RETURN','CASH',(SELECT given_on FROM org_advances WHERE advance_id=$3),9701`), "amount or day"},
		"given in the future":     {insert(x.finance, "expense.advance.given", "", givenColumns, `'GIVEN','PIX',current_date+3,$5,100`, driver.employee), "employee or day"},
		"another audit event":     {insert(x.finance, "expense.advance.given", id, returnColumns, `'RETURN','CASH',(SELECT given_on FROM org_advances WHERE advance_id=$3),1`), "audit"},
		"an old payment":          {insert(x.finance, "expense.advance.return", id, returnColumns+",payment_id", `'SETTLEMENT','OTHER',current_date,1,$5`, entries[1].(map[string]any)["entry_id"]), "payment unavailable"},
		"giving in use reversed":  {insert(x.finance, "expense.advance.reversal", id, returnColumns+",reversed_id", `'REVERSAL','OTHER',current_date,1,$3`), "already settled"},
		"settlement undone apart": {insert(x.finance, "expense.advance.reversal", id, returnColumns+",reversed_id", `'REVERSAL','OTHER',current_date,1,$5`, entries[1].(map[string]any)["entry_id"]), "entry unavailable"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, c.err, c.want)
		}
	}
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 2, 12000, 2300, 0, 9700)
}

// B-BR-EMP-775: a voided cost leaves its reimbursement overpaid and changes no
// advance; undoing the settlement reopens it.
func TestAdvanceOfAVoidedFuelingReopensWithItsReversal(t *testing.T) {
	x := advanceHTTP(t)
	id := x.give(t, x.person.employee, "30000")
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["quantity"], p["paid_total"], p["unit_price"], p["payer"] = "20000", "20000", "10000", "EMPLOYEE"
		p["reading"].(map[string]any)["value"] = "184200000"
	})
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	fueling := op.Snapshot().Entity.ID
	review := x.ask(t, x.owner, "/fuelings/"+fueling+"/review/read", map[string]any{}, 200, "")
	notes := map[string]any{}
	if warnings, ok := review["warnings"].([]any); ok {
		for _, raw := range warnings {
			notes[raw.(map[string]any)["code"].(string)] = "Synthetic checked warning"
		}
	}
	x.ask(t, x.owner, "/fuelings/"+fueling+"/review/decide", advanceCommand(t, 1, map[string]any{"decision": "OPEN"}), 200, "")
	x.ask(t, x.owner, "/fuelings/"+fueling+"/review/decide", advanceCommand(t, 2, map[string]any{"decision": "APPROVE", "warning_notes": notes}), 200, "")
	costs := x.holds(t, id, "PAID", 1, 30000, 0, 0, 30000)["costs"].([]any)
	if len(costs) != 1 || costs[0].(map[string]any)["category"] != "FUEL" || costs[0].(map[string]any)["remaining_centavos"] != "20000" {
		t.Fatal("fueling to settle", costs)
	}
	cost := costs[0].(map[string]any)["expense_id"].(string)
	settle := x.settling(t, 1, cost, 1, "20000")
	x.ask(t, x.finance, "/advances/"+id+"/settle", settle, 200, "")
	x.ask(t, x.owner, "/fuelings/"+fueling+"/void", advanceCommand(t, 3, map[string]any{"reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}), 200, "")
	if owed := x.ask(t, x.finance, "/reimbursements/"+cost+"/read", map[string]any{}, 200, ""); owed["state"] != "OVERPAID" || owed["paid_centavos"] != "20000" {
		t.Fatal("voided after the settlement", owed)
	}
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 2, 30000, 20000, 0, 10000)
	x.ask(t, x.finance, "/advances/"+id+"/reverse", x.undoing(t, 2, settle["operation_id"].(string)), 200, "")
	x.holds(t, id, "PAID", 3, 30000, 0, 0, 30000)
}

// B-BR-EMP-751, 764, 772 and 775: an advance settles what the company accepted,
// not what was submitted, and follows a correction of an approved fueling.
func TestAdvanceFollowsAPartialApprovalAndACorrectedFueling(t *testing.T) {
	x := advanceHTTP(t)
	id := x.give(t, x.person.employee, "30000")
	settle := func(revision int, cost, amount string, status int, code string) string {
		t.Helper()
		body := x.settling(t, revision, cost, 1, amount)
		x.ask(t, x.finance, "/advances/"+id+"/settle", body, status, code)
		return body["operation_id"].(string)
	}
	owed := func(cost, state, paid, remaining string) {
		t.Helper()
		if v := x.ask(t, x.finance, "/reimbursements/"+cost+"/read", map[string]any{}, 200, ""); v["state"] != state || v["paid_centavos"] != paid || v["remaining_centavos"] != remaining {
			t.Fatal("reimbursement", v)
		}
	}
	parking := x.cost(t, "EMPLOYEE", "6010", false)
	x.ask(t, x.owner, "/expenses/"+parking+"/review/decide", advanceCommand(t, 1, map[string]any{"decision": "OPEN"}), 200, "")
	x.ask(t, x.owner, "/expenses/"+parking+"/review/decide", advanceCommand(t, 2, map[string]any{"decision": "APPROVE", "approved_company_centavos": "4000", "reason": "Two hours were private"}), 200, "")
	settle(1, parking, "6010", 422, "VALIDATION_FAILED")
	settle(1, parking, "4001", 422, "VALIDATION_FAILED")
	settle(1, parking, "4000", 200, "")
	owed(parking, "SETTLED", "4000", "0")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 2, 30000, 4000, 0, 26000)

	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["quantity"], p["paid_total"], p["unit_price"], p["payer"] = "20000", "20000", "10000", "EMPLOYEE"
		p["reading"].(map[string]any)["value"] = "184200000"
	})
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	fueling := op.Snapshot().Entity.ID
	notes := func(raw any) map[string]any {
		out := map[string]any{}
		for _, code := range raw.([]any) {
			if v, ok := code.(map[string]any); ok {
				code = v["code"]
			}
			out[code.(string)] = "Synthetic checked warning"
		}
		return out
	}
	path := "/fuelings/" + fueling
	view := x.ask(t, x.owner, path+"/review/read", map[string]any{}, 200, "")
	x.ask(t, x.owner, path+"/review/decide", advanceCommand(t, 1, map[string]any{"decision": "OPEN"}), 200, "")
	x.ask(t, x.owner, path+"/review/decide", advanceCommand(t, 2, map[string]any{"decision": "APPROVE", "warning_notes": notes(view["warnings"])}), 200, "")
	cost := x.value(t, `SELECT id::text FROM org_expenses WHERE org_id=$1 AND fueling_id=$2`, fueling)
	paid := settle(2, cost, "20000", 200, "")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 3, 30000, 24000, 0, 6000)

	proposed := x.ask(t, x.owner, path+"/amendments/propose", advanceCommand(t, 3, map[string]any{"quantity": "15000", "paid_centavos": "15000", "fill": "FULL", "reason": "The receipt says fifteen litres"}), 200, "")
	owed(cost, "SETTLED", "20000", "0")
	view = x.ask(t, x.finance, path+"/review/read", map[string]any{}, 200, "")
	open := view["amendments"].([]any)[0].(map[string]any)
	x.ask(t, x.finance, path+"/amendments/decide", advanceCommand(t, 3, map[string]any{"amendment_id": proposed["amendment_id"], "decision": "APPROVE", "warning_notes": notes(open["warnings"])}), 200, "")
	owed(cost, "OVERPAID", "20000", "0")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 3, 30000, 24000, 0, 6000)
	x.ask(t, x.finance, "/advances/"+id+"/reverse", x.undoing(t, 3, paid), 200, "")
	owed(cost, "OPEN", "0", "15000")
	x.holds(t, id, "PARTIALLY_ACCOUNTED", 4, 30000, 4000, 0, 26000)
}

// B-BR-EMP-777, 778: pages, a person merged into another and a suspended company.
func TestAdvancesFollowTheEmployeeAndTheCompany(t *testing.T) {
	x := advanceHTTP(t)
	driver := x.person.employee
	duplicate := x.ask(t, x.owner, "/employees/create", advanceCommand(t, 0, map[string]any{"display_name": "Synthetic duplicate", "registration_number": "SYN-ADV", "work_email": "advance@example.invalid", "work_phone": "", "job_title": "", "home_unit_id": "", "allow_possible_duplicate": false}), 201, "")["employee_id"].(string)
	ids := map[string]bool{x.give(t, duplicate, "4000"): true, x.give(t, driver, "500"): true, x.give(t, driver, "60"): true}
	seen, cursor, last := map[string]bool{}, "", 0
	for {
		body := map[string]any{"limit": 2}
		if cursor != "" {
			body["cursor"] = cursor
		}
		page := x.ask(t, x.finance, "/advances/list", body, 200, "")
		for _, raw := range page["items"].([]any) {
			item := raw.(map[string]any)
			seen[item["advance_id"].(string)] = true
			if item["employee_id"] == driver && item["employee_open_centavos"] != "560" || item["employee_id"] == duplicate && item["employee_open_centavos"] != "4000" {
				t.Fatal("open per employee", item)
			}
		}
		if page["open_centavos"] != "4560" || page["open_records"] != float64(3) {
			t.Fatal("open", page)
		}
		if last++; last > 3 {
			t.Fatal("endless pages")
		}
		if cursor, _ = page["next_cursor"].(string); cursor == "" {
			break
		}
	}
	if len(seen) != len(ids) {
		t.Fatal("pages", seen, ids)
	}
	preview := x.ask(t, x.owner, "/employees/"+duplicate+"/merge/preview", map[string]any{"survivor_id": driver}, 200, "")
	x.ask(t, x.owner, "/employees/"+duplicate+"/merge/confirm", advanceCommand(t, int(preview["source"].(map[string]any)["identity_revision"].(float64)), map[string]any{"survivor_id": driver,
		"survivor_revision": preview["survivor"].(map[string]any)["identity_revision"], "review_digest": preview["review_digest"], "reviewed": true, "reason": "Synthetic duplicate"}), 200, "")
	mine := x.ask(t, incidentLogin(t, x.syncFixtureState.person, x.router), "/advances/mine/list", map[string]any{}, 200, "")
	if len(mine["items"].([]any)) != 3 || mine["open_centavos"] != "4560" {
		t.Fatal("advances of the merged record", mine)
	}
	x.ask(t, x.finance, "/advances/give", x.giving(t, duplicate, "70"), 200, "")
	if got := x.value(t, `SELECT employee_id::text FROM org_advances WHERE org_id=$1 AND given_centavos=70`); got != driver {
		t.Fatal("a new advance of a merged record", got == duplicate)
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE organizations SET state='SUSPENDED',suspension_reason='SECURITY',revision=revision+1 WHERE org_id=$1`, x.org); err != nil {
		t.Fatal(err)
	}
	x.ask(t, x.finance, "/advances/give", x.giving(t, driver, "80"), 403, "ORG_SUSPENDED")
}
