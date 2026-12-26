//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	period "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain/period"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// UC-APPR-01, EMP-EXP-005. The real signed receipt survives a return and
// correction. Each subsequent decision applies to exactly one revision.
func TestDirectExpenseReviewAndCorrectionThroughCompanyHTTP(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test location")
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(source), "../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(schema string, response map[string]any) {
		t.Helper()
		if err := document.Components.Schemas[schema].Value.VisitJSON(response); err != nil {
			t.Fatal("actual review wire violates contract", schema, err)
		}
	}
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	router := chi.NewRouter()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	pool := fx.f.RuntimePool(t, 4)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{62}, 32), Pool: pool, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	manager := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, manager, "FLEET_MANAGER", "ORG", "ACTIVE")
	author := incidentLogin(t, x.syncFixtureState.person, router)
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org + "/expenses/"
	queue := base + "review/list"
	call := func(who matrixPerson, path string, body any, status int, code, permission string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, path, body, status, code, permission, nil)
	}
	empty := map[string]any{}
	now := x.declaredNow(t)
	submit := func(at time.Time) string {
		t.Helper()
		op := x.directOp(t, x.syncFixtureState, at, nil)
		ack, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, ack, err)
		duplicate, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, duplicate, err)
		return op.Snapshot().Entity.ID
	}
	id := submit(now)
	second := submit(now.Add(time.Microsecond))
	fuel := x.op(t, x.syncFixtureState, now, nil)
	ack, err := x.process(t, x.syncFixtureState, fuel)
	x.accepted(t, fuel, ack, err, 0, 1)
	var projected string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_expenses WHERE org_id=$1 AND fueling_id=$2`, org, fuel.Snapshot().Entity.ID).Scan(&projected); err != nil {
		t.Fatal(err)
	}
	call(owner, base+projected+"/review/read", empty, 404, "NOT_FOUND", "")
	call(manager, queue, empty, 403, "FORBIDDEN", "exp.expense.review")
	call(driver, queue, empty, 403, "FORBIDDEN", "exp.expense.review")
	call(owner, queue, map[string]any{"history": nil}, 400, "MALFORMED", "")
	call(owner, queue, map[string]any{"limit": 101}, 400, "MALFORMED", "")
	first := call(owner, queue, map[string]any{"limit": 1}, 200, "", "")
	check("EnterpriseExpenseReviewPage", first)
	cursor, _ := first["next_cursor"].(string)
	if len(first["items"].([]any)) != 1 || cursor == "" {
		t.Fatal("missing next page")
	}
	next := map[string]any{"limit": 1, "cursor": cursor}
	secondPage := call(owner, queue, next, 200, "", "")
	if secondPage["next_cursor"] != "" || len(secondPage["items"].([]any)) != 1 || first["items"].([]any)[0].(map[string]any)["expense_id"] == secondPage["items"].([]any)[0].(map[string]any)["expense_id"] {
		t.Fatal("cursor duplicated or lost an expense")
	}
	call(owner, queue, map[string]any{"limit": 1, "cursor": cursor, "history": true}, 400, "MALFORMED", "")
	call(owner, base+"mine/list", next, 400, "MALFORMED", "")
	call(author, queue, next, 400, "MALFORMED", "")
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	foreign := "/v1/orgs/" + other.scope.OrgID().String() + "/expenses/"
	call(owner, foreign+"review/list", empty, 404, "NOT_FOUND", "")
	outsider := owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	call(outsider, foreign+"review/list", next, 400, "MALFORMED", "")
	call(outsider, foreign+id+"/review/read", empty, 404, "NOT_FOUND", "")
	if len(call(outsider, foreign+"review/list", empty, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("other organization saw the queue")
	}
	path := base + id + "/"
	call(driver, path+"mine/read", empty, 404, "NOT_FOUND", "")
	call(owner, path+"mine/read", empty, 404, "NOT_FOUND", "")
	if len(call(driver, base+"mine/list", map[string]any{"history": true}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("driver saw another author's expenses")
	}
	linkGrants(t, fx)
	receipt := matrixStoredDocument(t, fx, router, author)
	call(author, "/v1/orgs/"+org+"/documents/"+receipt+"/links/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": "EXPENSE", "id": id}}, 201, "", "")
	view := call(owner, path+"review/read", empty, 200, "", "")
	check("EnterpriseExpenseReviewView", view)
	docs := view["attachments"].([]any)
	if len(docs) != 1 || len(docs[0].(map[string]any)) != 2 || docs[0].(map[string]any)["document_id"] != receipt || view["paid_centavos"] != "1250" || view["payer"] != "EMPLOYEE" || view["state"] != "SUBMITTED" {
		t.Fatal("wrong expense or document metadata")
	}
	month := view["reporting_day"].(string)[:7]
	periods := periodStoreFor(t, fx.legalFixtureState)
	transition := func(action period.Action, revision int64, reason string) int64 {
		t.Helper()
		a, _, err := periodWrite(t, fx.legalFixtureState, periods, periodOwner(fx.legalFixtureState), fx.member, periodCmd(t, action, month, revision, reason))
		if err != nil {
			t.Fatal(err)
		}
		return a.Revision
	}
	decision := func(kind string, sequence int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind}
	}
	decide := path + "review/decide"
	open := decision("OPEN", 1)
	call(author, decide, open, 409, "SELF_APPROVAL", "")
	call(owner, decide, open, 200, "", "")
	call(owner, decide, decision("RETURN", 2), 422, "VALIDATION_FAILED", "")
	returned := decision("RETURN", 2)
	returned["reason"] = "Synthetic amount mismatch"
	call(owner, decide, returned, 200, "", "")
	// B-BR-EMP-845: only the author is told, once, also after a retry.
	if call(owner, decide, returned, 200, "", "")["replayed"] != true {
		t.Fatal("return not replayed")
	}
	if told := decisionNotices(t, fx, id, author.member); told != "EXPENSE RETURNED 1 1 1" {
		t.Fatal("notice of the returned expense", told)
	}
	returns := base + "mine/returns/list"
	returnNotice := checkMyReturn(t, fx, call, author, driver, returns, id, returned["reason"].(string))
	check("EnterpriseOwnReturnsPage", call(author, returns, empty, 200, "", ""))
	if mine := call(author, base+"mine/list", empty, 200, "", "")["items"].([]any); len(mine) != 1 || mine[0].(map[string]any)["expense_id"] != id {
		t.Fatal("return missing on author queue")
	}
	if mine := call(author, path+"mine/read", empty, 200, "", ""); mine["history"].([]any)[2].(map[string]any)["reason"] != returned["reason"] {
		t.Fatal("author lacks the reason")
	}
	resubmit := path + "mine/resubmit"
	correction := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "category": "PARKING", "payer": "EMPLOYEE", "paid_centavos": "980", "company_centavos": "981"}
	call(owner, resubmit, correction, 404, "NOT_FOUND", "")
	call(driver, resubmit, correction, 404, "NOT_FOUND", "")
	call(author, resubmit, correction, 422, "VALIDATION_FAILED", "")
	correction["company_centavos"] = "800"
	locked := transition(period.ActionClose, 1, "")
	call(author, resubmit, correction, 409, "PERIOD_LOCKED", "")
	if call(owner, decide, returned, 200, "", "")["replayed"] != true {
		t.Fatal("period closure invalidated a retry")
	}
	reopened := transition(period.ActionReopen, locked, "Synthetic receipt correction")
	corrected := call(author, resubmit, correction, 200, "", "")
	if len(call(author, returns, map[string]any{"notice_id": returnNotice}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("old notice opened a resubmitted expense")
	}
	check("EnterpriseExpenseReviewResult", corrected)
	if corrected["revision"] != float64(2) || corrected["sequence"] != float64(4) || corrected["state"] != "SUBMITTED" {
		t.Fatal("resubmit did not create a new revision")
	}
	if call(author, resubmit, correction, 200, "", "")["replayed"] != true {
		t.Fatal("correction not replayed")
	}
	correction["company_centavos"] = "799"
	call(author, resubmit, correction, 409, "OPERATION_ID_REUSED", "")
	call(owner, decide, decision("OPEN", 4), 200, "", "")
	call(owner, decide, decision("APPROVE", 2), 409, "CONFLICT", "")
	approve := decision("APPROVE", 5)
	locked = transition(period.ActionClose, reopened, "")
	call(owner, decide, approve, 409, "PERIOD_LOCKED", "")
	transition(period.ActionReopen, locked, "Synthetic approval evidence")
	// Two independent deliveries of the same operation must converge.
	raw, err := json.Marshal(approve)
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		req := httptest.NewRequest(http.MethodPost, deviceTestOrigin+decide, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.Header.Set("X-CSRF", owner.csrf)
		req.AddCookie(owner.cookie)
		go func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			replies <- w
		}()
	}
	replays := 0
	for range 2 {
		w := <-replies
		var result struct {
			State              string
			Revision, Sequence int
			Replayed           bool
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Revision != 2 || result.Sequence != 6 || result.State != "APPROVED" {
			t.Fatal("concurrent approval", w.Code)
		}
		if result.Replayed {
			replays++
		}
	}
	if replays != 1 {
		t.Fatal("concurrent approval did not replay exactly once")
	}
	view = call(owner, path+"review/read", empty, 200, "", "")
	check("EnterpriseExpenseReviewView", view)
	history := view["history"].([]any)
	if len(history) != 6 || history[0].(map[string]any)["paid_centavos"] != "1250" || history[3].(map[string]any)["kind"] != "RESUBMIT" || view["company_centavos"] != "800" || view["category"] != "PARKING" || view["state"] != "APPROVED" {
		t.Fatal("approval lost the original or corrected values")
	}
	rejectPath := base + second + "/review/decide"
	call(owner, rejectPath, decision("OPEN", 1), 200, "", "")
	call(owner, rejectPath, decision("REJECT", 2), 422, "VALIDATION_FAILED", "")
	reject := decision("REJECT", 2)
	reject["reason"] = "Synthetic invalid receipt"
	call(owner, rejectPath, reject, 200, "", "")
	if len(call(owner, queue, empty, 200, "", "")["items"].([]any)) != 0 || len(call(owner, queue, map[string]any{"history": true}, 200, "", "")["items"].([]any)) != 2 {
		t.Fatal("decided records remain pending or history includes fuel costs")
	}
	var correct bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT
 (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND id=$2 AND paid_centavos=1250 AND company_centavos=1250 AND revision=1)=1
 AND (SELECT count(*) FROM org_expense_review_entries WHERE org_id=$1 AND expense_id=$2)=5
 AND (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND target_id=$2 AND target_type='expense.review')=5
 AND (SELECT sum(company_centavos) FROM org_expense_review_entries WHERE org_id=$1 AND state='APPROVED')=800`, org, id).Scan(&correct); err != nil || !correct {
		t.Fatal("duplicate cost, changed original or incomplete audit", err)
	}
	if err := database.WithOrgTx(t.Context(), pool, other.scope, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM org_expense_review_entries WHERE expense_id=$1`, id).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("runtime RLS exposed a foreign decision")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The original approval and the second rejection must both stay absent.
	if len(call(author, returns, empty, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("rejection or approval became actionable")
	}
	returnExpense := func(id string, sequence int) {
		t.Helper()
		path := base + id + "/review/decide"
		call(owner, path, decision("OPEN", sequence), 200, "", "")
		giveBack := decision("RETURN", sequence+1)
		giveBack["reason"] = "Synthetic missing receipt"
		call(owner, path, giveBack, 200, "", "")
	}
	third := submit(now.Add(2 * time.Microsecond))
	returnExpense(third, 1)
	firstNotice := checkMyReturn(t, fx, call, author, driver, returns, third, "Synthetic missing receipt")
	correction["operation_id"] = onboardingID(t)
	call(author, base+third+"/mine/resubmit", correction, 200, "", "")
	returnExpense(third, 4)
	if len(call(author, returns, map[string]any{"notice_id": firstNotice}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("superseded notice opened a later decision for the same expense")
	}
	fourth := submit(now.Add(3 * time.Microsecond))
	returnExpense(fourth, 1)
	firstReturns := call(author, returns, map[string]any{"limit": 1}, 200, "", "")
	check("EnterpriseOwnReturnsPage", firstReturns)
	returnCursor := firstReturns["next_cursor"].(string)
	if returnCursor == "" {
		t.Fatal("missing continuation")
	}
	continuation := map[string]any{"limit": 1, "cursor": returnCursor}
	call(driver, returns, continuation, 400, "MALFORMED", "")
	call(author, base+"mine/list", continuation, 400, "MALFORMED", "")
	call(author, returns, map[string]any{"limit": 2, "cursor": returnCursor}, 400, "MALFORMED", "")
	call(author, returns, map[string]any{"notice_id": firstNotice, "cursor": returnCursor}, 400, "MALFORMED", "")
	lastReturns := call(author, returns, continuation, 200, "", "")
	a, b := firstReturns["items"].([]any), lastReturns["items"].([]any)
	if len(a) != 1 || len(b) != 1 || lastReturns["next_cursor"] != "" ||
		a[0].(map[string]any)["record_id"] != min(third, fourth) || b[0].(map[string]any)["record_id"] != max(third, fourth) {
		t.Fatal("returns lost, duplicated or misordered an expense")
	}

	// Expire the original session without revoking the account family.
	if _, err := x.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET
    authenticated_at=authenticated_at-interval '9 hours',created_at=created_at-interval '9 hours',
    last_seen_at=last_seen_at-interval '9 hours',expires_at=expires_at-interval '9 hours' WHERE family_id=$1`, x.syncFixtureState.person.auth.Session.FamilyID); err != nil {
		t.Fatal(err)
	}
	call(author, returns, empty, 401, "UNAUTHENTICATED", "")
	author = incidentLogin(t, x.syncFixtureState.person, router)
	if len(call(author, returns, empty, 200, "", "")["items"].([]any)) != 2 {
		t.Fatal("valid login lost returns")
	}
	if _, err := x.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET revoked_at=clock_timestamp() WHERE id=$1`, owner.session); err != nil {
		t.Fatal(err)
	}
	call(owner, queue, empty, 401, "UNAUTHENTICATED", "")
	call(owner, decide, approve, 401, "UNAUTHENTICATED", "")

	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, author.member); err != nil {
		t.Fatal(err)
	}
	call(author, returns, empty, 404, "NOT_FOUND", "")
}
