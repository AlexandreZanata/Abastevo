//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// BUC-EMP-363, B-BR-EMP-666..669 through the actual company gateway, audit
// ledger and runtime login on PostGIS.
func TestReimbursementIsPaidOnceAndReversedOnce(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	finance, auditor := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, finance, "FINANCE", "ORG", "ACTIVE")
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	call := func(who matrixPerson, path string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, body, status, code, "", nil)
	}
	expense := func(payer string) string {
		t.Helper()
		op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
			p["payer"], p["paid_total"], p["company_amount"] = payer, "3250", "3250"
		})
		ack, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, ack, err)
		return op.Snapshot().Entity.ID
	}
	approve := func(id string) {
		t.Helper()
		for revision, decision := range []string{"OPEN", "APPROVE"} {
			call(owner, "/expenses/"+id+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision + 1, "decision": decision}, 200, "")
		}
	}
	toll, company := expense("EMPLOYEE"), expense("COMPANY")
	list := func(who matrixPerson, body map[string]any) map[string]any {
		t.Helper()
		return call(who, "/reimbursements/list", body, 200, "")
	}
	// Nothing is owed before the approval, and a company payment never is.
	if got := list(finance, map[string]any{"history": true}); len(got["items"].([]any)) != 0 || got["open_centavos"] != "0" {
		t.Fatal("a pending expense is owed", got)
	}
	approve(toll)
	approve(company)
	got := list(finance, map[string]any{})
	items := got["items"].([]any)
	if len(items) != 1 || got["open_centavos"] != "3250" || got["open_records"] != float64(1) {
		t.Fatal("open reimbursements", got)
	}
	if item := items[0].(map[string]any); item["expense_id"] != toll || item["state"] != "OPEN" || item["revision"] != float64(1) || item["remaining_centavos"] != "3250" || item["source"] != "DIRECT" {
		t.Fatal("reimbursement", item)
	}
	matrixCall(t, fx, router, auditor, base+"/reimbursements/list", map[string]any{}, 403, "FORBIDDEN", "fin.payment.record", nil)

	day := items[0].(map[string]any)["reporting_day"].(string)
	pay := func(revision int, amount string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "amount_centavos": amount, "paid_on": day, "method": "TRANSFER", "note": "Synthetic transfer"}
	}
	path := "/reimbursements/" + toll
	call(finance, path+"/pay", pay(1, "3251"), 422, "VALIDATION_FAILED")
	future := pay(1, "1")
	future["paid_on"] = time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	matrixCall(t, fx, router, finance, base+path+"/pay", future, 422, "VALIDATION_FAILED", "paid_on:AFTER_TODAY", nil)
	call(finance, "/reimbursements/"+company+"/pay", pay(1, "1"), 404, "NOT_FOUND")
	call(finance, "/reimbursements/"+onboardingID(t)+"/read", map[string]any{}, 404, "NOT_FOUND")
	matrixCall(t, fx, router, auditor, base+path+"/pay", pay(1, "1"), 403, "FORBIDDEN", "fin.payment.record", nil)

	first := pay(1, "2000")
	if got := call(finance, path+"/pay", first, 200, ""); got["revision"] != float64(2) || got["replayed"] != false {
		t.Fatal("first payment", got)
	}
	if got := call(finance, path+"/pay", first, 200, ""); got["revision"] != float64(2) || got["replayed"] != true {
		t.Fatal("replayed payment", got)
	}
	first["amount_centavos"] = "1999"
	call(finance, path+"/pay", first, 409, "OPERATION_ID_REUSED")
	call(finance, path+"/pay", pay(1, "1250"), 409, "CONFLICT")

	// Two people pay the rest at once: one records it, the other conflicts.
	statuses := make([]int, 2)
	var race sync.WaitGroup
	for i, who := range []matrixPerson{finance, owner} {
		raw, err := json.Marshal(pay(2, "1250"))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+path+"/pay", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", who.csrf)
		r.AddCookie(who.cookie)
		race.Go(func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			statuses[i] = w.Code
		})
	}
	race.Wait()
	if statuses[0]+statuses[1] != 200+409 {
		t.Fatal("concurrent payments", statuses)
	}
	view := call(finance, path+"/read", map[string]any{}, 200, "")
	entries := view["entries"].([]any)
	if view["state"] != "SETTLED" || view["paid_centavos"] != "3250" || view["remaining_centavos"] != "0" || len(entries) != 2 {
		t.Fatal("settled", view)
	}
	if got := list(finance, map[string]any{}); len(got["items"].([]any)) != 0 || got["open_records"] != float64(0) {
		t.Fatal("a settled one is still open", got)
	}

	// The wrong payment is reversed once, with a reason, and stays visible.
	second := entries[1].(map[string]any)["entry_id"]
	back := func(revision int, entry any, reason string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "entry_id": entry, "reason": reason}
	}
	call(finance, path+"/reverse", back(3, second, ""), 422, "VALIDATION_FAILED")
	call(finance, path+"/reverse", back(3, onboardingID(t), "Synthetic"), 404, "NOT_FOUND")
	if got := call(finance, path+"/reverse", back(3, second, "Paid to another person"), 200, ""); got["revision"] != float64(4) {
		t.Fatal("reversal", got)
	}
	call(finance, path+"/reverse", back(4, second, "Again"), 409, "CONFLICT")
	view = call(finance, path+"/read", map[string]any{}, 200, "")
	last := view["entries"].([]any)[2].(map[string]any)
	if view["state"] != "PARTIALLY_SETTLED" || view["remaining_centavos"] != "1250" || last["kind"] != "REVERSAL" || last["amount_centavos"] != "1250" || last["reversed_entry_id"] != second || last["method"] != "TRANSFER" {
		t.Fatal("after the reversal", view)
	}
	// No payment changes the cost, and the amount stays out of the audit log.
	var cost, leaks int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT company_centavos FROM org_expenses WHERE org_id=$1 AND id=$2),
	 (SELECT count(*) FROM org_audit_events a WHERE a.org_id=$1 AND a.target_type='expense.reimbursement' AND to_jsonb(a)::text ~ '[^0-9a-f.-](2000|1250)[^0-9a-f.-]')`, fx.scope.OrgID().String(), toll).Scan(&cost, &leaks); err != nil || cost != 3250 || leaks != 0 {
		t.Fatal("cost or audit", cost, leaks, err)
	}
	// The ledger refuses edits and a second scope even for the table owner's path.
	if _, err := fx.f.Admin.Exec(t.Context(), `UPDATE org_reimbursement_entries SET amount_centavos=1`); err == nil {
		t.Fatal("a recorded payment was edited")
	}
}

// The employee sees only their own list, is told about each change, and never
// records their own payment, whatever role they hold.
func TestReimbursementOfTheEmployeeItself(t *testing.T) {
	x := detectionFixture(t)
	fx := x.deviceFixtureState
	finance := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, finance, "FINANCE", "ORG", "ACTIVE")
	op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["payer"], p["paid_total"], p["company_amount"] = "EMPLOYEE", "3250", "3250"
	})
	ack, err := x.processDirect(t, x.syncFixtureState, op)
	x.directAccepted(t, op, ack, err)
	id := op.Snapshot().Entity.ID
	for revision, decision := range []string{"OPEN", "APPROVE"} {
		x.post(t, "/expenses/"+id+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision + 1, "decision": decision}, 200, "")
	}
	pay := func() map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "amount_centavos": "3250", "paid_on": "", "method": "PIX"}
	}
	// Another person's own list is empty.
	mine := matrixCall(t, fx, x.router, finance, x.base+"/reimbursements/mine/list", map[string]any{"history": true}, 200, "", "", nil)
	if len(mine["items"].([]any)) != 0 || mine["open_centavos"] != "0" {
		t.Fatal("someone else's reimbursement in the own list", mine)
	}
	day := x.text(t, `SELECT reporting_day::text FROM org_expenses WHERE org_id=$1 AND origin_kind='DIRECT'`)
	body := pay()
	body["paid_on"] = day
	// The database refuses the beneficiary even without the application.
	tx, err := fx.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	org := x.scope.OrgID().String()
	if _, err = tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
		t.Fatal(err)
	}
	own := onboardingID(t)
	if _, err = tx.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
	 SELECT e.org_id,$3::uuid,m.account_id,'expense.reimbursement.payment','expense.reimbursement',e.id,repeat('a',64)
	 FROM org_expenses e JOIN org_memberships m ON (m.org_id,m.id)=(e.org_id,e.author_membership_id) WHERE e.org_id=$1 AND e.id=$2`, org, id, own); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), `INSERT INTO org_reimbursement_entries(org_id,expense_id,sequence,id,kind,amount_centavos,paid_on,method,note,actor_membership_id)
	 SELECT org_id,id,1,$3::uuid,'PAYMENT',3250,reporting_day,'PIX','',author_membership_id FROM org_expenses WHERE org_id=$1 AND id=$2`, org, id, own)
	if err == nil || !strings.Contains(err.Error(), "beneficiary") {
		t.Fatal("the beneficiary recorded their own payment", err)
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	as := func(who matrixPerson, path string, body map[string]any, status int, code, denied string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, x.router, who, x.base+path, body, status, code, denied, nil)
	}
	mine = as(author, "/reimbursements/mine/list", map[string]any{}, 200, "", "")
	if items := mine["items"].([]any); len(items) != 1 || items[0].(map[string]any)["expense_id"] != id || mine["open_centavos"] != "3250" {
		t.Fatal("own reimbursements", mine)
	}
	as(author, "/reimbursements/"+id+"/read", map[string]any{}, 403, "FORBIDDEN", "fin.payment.record")
	as(author, "/reimbursements/"+id+"/pay", body, 403, "FORBIDDEN", "fin.payment.record")
	matrixAssign(t, fx, author, "FINANCE", "ORG", "ACTIVE")
	as(author, "/reimbursements/"+id+"/pay", body, 409, "SELF_APPROVAL", "")
	if got := matrixCall(t, fx, x.router, finance, x.base+"/reimbursements/"+id+"/pay", body, 200, "", "", nil); got["revision"] != float64(2) {
		t.Fatal("payment", got)
	}
	notices := x.text(t, `SELECT count(*)||' '||COALESCE(max(r.params::text),'') FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
	 WHERE n.org_id=$1 AND r.kind='exp.reimbursement.changed'`)
	if notices != `1 {"change": "PAYMENT"}` {
		t.Fatal("notice", notices)
	}
	mine = as(author, "/reimbursements/mine/list", map[string]any{}, 200, "", "")
	if len(mine["items"].([]any)) != 0 || mine["open_centavos"] != "0" {
		t.Fatal("a settled one is still open for the employee", mine)
	}
}

// A fueling that an employee paid is owed too. Voiding it after the payment
// leaves an amount to return, which no longer counts as owed.
func TestReimbursementOfAVoidedFuelingWaitsForItsReturn(t *testing.T) {
	x := detectionFixture(t)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["quantity"], p["paid_total"], p["unit_price"], p["payer"] = "20000", "20000", "10000", "EMPLOYEE"
		p["reading"].(map[string]any)["value"] = "184200000"
	})
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	fueling, notes := op.Snapshot().Entity.ID, map[string]any{}
	for _, code := range x.codes(t, fueling) {
		notes[code] = "Synthetic checked warning"
	}
	x.decide(t, fueling, "OPEN", "", 1, nil)
	x.decide(t, fueling, "APPROVE", "", 2, notes)
	only := func(open string) map[string]any {
		t.Helper()
		got := x.post(t, "/reimbursements/list", map[string]any{}, 200, "")
		items := got["items"].([]any)
		if len(items) != 1 || got["open_centavos"] != open {
			t.Fatal("reimbursements", got)
		}
		return items[0].(map[string]any)
	}
	owed := only("20000")
	if owed["source"] != "FUELING" || owed["category"] != "FUEL" || owed["state"] != "OPEN" {
		t.Fatal("fueling reimbursement", owed)
	}
	id := owed["expense_id"].(string)
	x.post(t, "/reimbursements/"+id+"/pay", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "amount_centavos": "20000", "paid_on": owed["reporting_day"], "method": "PAYROLL"}, 200, "")
	x.post(t, "/fuelings/"+fueling+"/void", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}, 200, "")
	if got := only("0"); got["state"] != "OVERPAID" || got["due_centavos"] != "0" || got["paid_centavos"] != "20000" || got["remaining_centavos"] != "0" {
		t.Fatal("voided after the payment", got)
	}
	view := x.post(t, "/reimbursements/"+id+"/read", map[string]any{}, 200, "")
	entry := view["entries"].([]any)[0].(map[string]any)["entry_id"]
	x.post(t, "/reimbursements/"+id+"/pay", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "amount_centavos": "1", "paid_on": owed["reporting_day"], "method": "PIX"}, 422, "VALIDATION_FAILED")
	x.post(t, "/reimbursements/"+id+"/reverse", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "entry_id": entry, "reason": "Synthetic returned amount"}, 200, "")
	if got := x.post(t, "/reimbursements/list", map[string]any{}, 200, ""); len(got["items"].([]any)) != 0 {
		t.Fatal("a returned amount is still open", got)
	}
}
