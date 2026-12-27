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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// B-BR-EMP-625, SCR-FUEL-05: a reviewer must be able to find the signed
// submission, inspect its evidence and make a single decision without
// mutating the signed fact, the separate cost or another organization.
func TestFuelingReviewQueueAndDecisionsThroughCompanyHTTP(t *testing.T) {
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
	x := fuelingFixture(t)
	fx := x.deviceFixtureState
	router := chi.NewRouter()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	pool := fx.f.RuntimePool(t, 4)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{
		Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{27}, 32), Pool: pool, Accounts: &accounts,
	}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	unit := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, unit, "FLEET_MANAGER", "UNIT", "ACTIVE")
	author := incidentLogin(t, x.syncFixtureState.person, router)
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org + "/fuelings/"
	queue := base + "review/list"
	call := func(who matrixPerson, path string, body any, status int, code, permission string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, path, body, status, code, permission, nil)
	}
	empty := map[string]any{}
	at := x.declaredNow(t)
	op := x.op(t, x.syncFixtureState, at, nil)
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 0, 1)
	duplicate, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, duplicate, err, 0, 1)
	id := op.Snapshot().Entity.ID
	otherOp := x.op(t, x.syncFixtureState, at.Add(time.Microsecond), func(_, payload map[string]any) {
		payload["quantity"], payload["paid_total"] = "140000", "90860"
		payload["reading"], payload["missing_reading_reason"] = nil, "Synthetic meter unavailable"
	})
	ack, err = x.process(t, x.syncFixtureState, otherOp)
	x.accepted(t, otherOp, ack, err, 0, 0)
	otherID := otherOp.Snapshot().Entity.ID
	linkGrants(t, fx)
	receipt := matrixStoredDocument(t, fx, router, author)
	call(author, "/v1/orgs/"+org+"/documents/"+receipt+"/links/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": "FUELING", "id": id},
	}, 201, "", "")
	call(driver, queue, empty, 403, "FORBIDDEN", "fuel.fueling.review")
	// B-BR-EMP-700: both fuelings happened in the manager's unit.
	if mine := call(unit, queue, empty, 200, "", "")["items"].([]any); len(mine) != 2 {
		t.Fatal("the unit manager's queue", mine)
	}
	call(owner, queue, map[string]any{"limit": 101}, 400, "MALFORMED", "")
	call(owner, queue, map[string]any{"org_id": org}, 400, "MALFORMED", "")
	first := call(owner, queue, map[string]any{"limit": 1}, 200, "", "")
	check("EnterpriseFuelingReviewPage", first)
	items, ok := first["items"].([]any)
	cursor, _ := first["next_cursor"].(string)
	if !ok || len(items) != 1 || cursor == "" || first["data_mode"] != "SYNTHETIC" {
		t.Fatal("first page lacks a bounded continuation")
	}
	next := map[string]any{"limit": 1, "cursor": cursor}
	call(owner, queue, map[string]any{"limit": 1, "cursor": cursor, "history": true}, 400, "MALFORMED", "")
	call(author, queue, next, 400, "MALFORMED", "")
	second := call(owner, queue, next, 200, "", "")
	rest, ok := second["items"].([]any)
	if !ok || len(rest) != 1 || second["next_cursor"] != "" {
		t.Fatal("second page duplicated or lost a submission")
	}
	ids := map[any]bool{}
	for _, item := range []any{items[0], rest[0]} {
		row := item.(map[string]any)
		ids[row["fueling_id"]] = true
		if row["state"] != "SUBMITTED" || row["sequence"] != float64(1) || row["asset_id"] != x.vehicle.AssetID ||
			row["product"] != "DIESEL_S10" || row["unit"] != "L" || row["fueling_id"] == id && (row["quantity"] != "150000" || row["paid_centavos"] != "97350") {
			t.Fatal("queue does not reflect the signed submission")
		}
	}
	if !ids[id] || !ids[otherID] {
		t.Fatal("queue identifiers differ from submitted fuelings")
	}
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	foreign := "/v1/orgs/" + other.scope.OrgID().String() + "/fuelings/"
	call(owner, foreign+"review/list", empty, 404, "NOT_FOUND", "")
	// The same account now has two current roles. The second context still
	// cannot consume the first organization's cursor or open its records.
	outsider := owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	call(outsider, foreign+"review/list", next, 400, "MALFORMED", "")
	call(outsider, foreign+id+"/review/read", empty, 404, "NOT_FOUND", "")
	if rows := call(outsider, foreign+"review/list", empty, 200, "", "")["items"].([]any); len(rows) != 0 {
		t.Fatal("foreign organization exposed a fueling")
	}
	mine := base + id + "/mine/read"
	reader, auditor := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, reader, "SUPERVISOR", "ORG", "ACTIVE")
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	call(reader, mine, empty, 404, "NOT_FOUND", "")
	call(auditor, mine, empty, 403, "FORBIDDEN", "fuel.fueling.read")
	own := call(author, mine, empty, 200, "", "")
	check("EnterpriseOwnFuelingReview", own)
	if len(own) != 7 || own["state"] != "SUBMITTED" || own["reason"] != "" || own["sequence"] != float64(1) ||
		own["revision"] != float64(1) || own["fueling_id"] != id || own["data_mode"] != "SYNTHETIC" {
		t.Fatal("own result is not the current submission or includes private review metadata")
	}
	call(owner, mine, empty, 404, "NOT_FOUND", "")
	call(driver, mine, empty, 404, "NOT_FOUND", "")
	call(outsider, foreign+id+"/mine/read", empty, 404, "NOT_FOUND", "")
	call(author, mine, map[string]any{"membership_id": owner.member}, 400, "MALFORMED", "")
	path := base + id + "/review/"
	view := call(owner, path+"read", empty, 200, "", "")
	check("EnterpriseFuelingReviewView", view)
	docs, ok := view["attachments"].([]any)
	if !ok || len(docs) != 1 || len(docs[0].(map[string]any)) != 2 || docs[0].(map[string]any)["document_id"] != receipt ||
		docs[0].(map[string]any)["storage_state"] != "STORED" || view["fueling_id"] != id || view["paid_centavos"] != "97350" {
		t.Fatal("review lost document metadata, exposed content, or lost the stored total")
	}
	// JRN-08: the reviewer needs to know who paid before deciding.
	if view["payer"] != "COMPANY" && view["payer"] != "EMPLOYEE" || view["payment_method"] == "" || view["payment_method"] == nil {
		t.Fatal("the review does not say who paid the fueling", view["payer"], view["payment_method"])
	}
	month := view["reporting_day"].(string)[:7]
	periods := periodStoreFor(t, fx.legalFixtureState)
	transition := func(action period.Action, revision int64, reason string) int64 {
		t.Helper()
		a, _, e := periodWrite(t, fx.legalFixtureState, periods, periodOwner(fx.legalFixtureState), fx.member, periodCmd(t, action, month, revision, reason))
		if e != nil {
			t.Fatal(e)
		}
		return a.Revision
	}
	cmd := func(decision string, sequence int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": decision}
	}
	open := cmd("OPEN", 1)
	call(author, path+"decide", open, 409, "SELF_APPROVAL", "")
	call(owner, path+"decide", open, 200, "", "")
	// A later review must not invalidate the original signed receipt.
	if replay, e := x.process(t, x.syncFixtureState, op); e != nil || !bytes.Equal(replay.CanonicalBytes(), duplicate.CanonicalBytes()) {
		t.Fatal("opening the review changed the submission receipt", e)
	}
	locked := transition(period.ActionClose, 1, "")
	if call(owner, path+"decide", open, 200, "", "")["replayed"] != true {
		t.Fatal("locking invalidated an authorized replay")
	}
	reject := cmd("REJECT", 2)
	reject["reason"], reject["fuel_entered_tank"] = "Synthetic receipt mismatch", false
	call(owner, path+"decide", reject, 409, "PERIOD_LOCKED", "")
	if call(owner, path+"read", empty, 200, "", "")["state"] != "IN_REVIEW" {
		t.Fatal("locked review changed state")
	}
	transition(period.ActionReopen, locked, "Synthetic evidence supplied")
	missingReason := cmd("REJECT", 2)
	missingReason["fuel_entered_tank"] = false
	call(owner, path+"decide", missingReason, 422, "VALIDATION_FAILED", "")
	// Concurrent identical decisions must leave a single persisted outcome.
	raw, err := json.Marshal(reject)
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		request := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path+"decide", bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", deviceTestOrigin)
		request.Header.Set("X-CSRF", owner.csrf)
		request.AddCookie(owner.cookie)
		go func() {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			replies <- response
		}()
	}
	replayed := 0
	for range 2 {
		reply := <-replies
		var decision struct {
			State    string
			Replayed bool
		}
		if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &decision) != nil || decision.State != "REJECTED" {
			t.Fatalf("concurrent rejection failed: %d", reply.Code)
		}
		if decision.Replayed {
			replayed++
		}
	}
	if replayed != 1 {
		t.Fatal("concurrent retry did not replay exactly once")
	}
	// B-BR-EMP-845: two deliveries of one rejection tell the author once.
	if told := decisionNotices(t, fx, id, author.member); told != "FUELING REJECTED 1 1 1" {
		t.Fatal("notice of the rejected fueling", told)
	}
	call(owner, path+"decide", cmd("APPROVE", 2), 409, "CONFLICT", "")
	view = call(owner, path+"read", empty, 200, "", "")
	check("EnterpriseFuelingReviewView", view)
	history, ok := view["history"].([]any)
	if !ok || len(history) != 3 || history[2].(map[string]any)["reason"] != reject["reason"] || history[2].(map[string]any)["fuel_entered_tank"] != false ||
		history[2].(map[string]any)["recorded_at"] == nil || view["state"] != "REJECTED" {
		t.Fatal("rejection lost its evidence")
	}
	own = call(author, mine, empty, 200, "", "")
	check("EnterpriseOwnFuelingReview", own)
	if own["reason"] != reject["reason"] || own["state"] != "REJECTED" || own["sequence"] != float64(3) {
		t.Fatal("author could not read the rejection")
	}
	pending := call(owner, queue, empty, 200, "", "")["items"].([]any)
	if len(pending) != 1 || pending[0].(map[string]any)["fueling_id"] != otherID {
		t.Fatal("decided record still pending")
	}
	all := call(owner, queue, map[string]any{"history": true}, 200, "", "")["items"].([]any)
	if len(all) != 2 {
		t.Fatal("history lost a decision")
	}
	var reviews, expenses, audits int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT
       (SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2),
       (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND fueling_id=$2),
       (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND target_id=$2 AND target_type='fueling.review')`, org, id).
		Scan(&reviews, &expenses, &audits); err != nil || reviews != 3 || expenses != 1 || audits != 2 {
		t.Fatal("review duplicated a decision, expense or audit", err)
	}
	returned := cmd("RETURN", 2)
	returned["reason"] = "Conferir quantidade abastecida"
	call(owner, base+otherID+"/review/decide", cmd("OPEN", 1), 200, "", "")
	call(owner, base+otherID+"/review/decide", returned, 200, "", "")
	own = call(author, base+otherID+"/mine/read", empty, 200, "", "")
	if own["state"] != "RETURNED" || own["reason"] != returned["reason"] || own["revision"] != float64(1) || own["sequence"] != float64(3) {
		t.Fatal("author could not distinguish a return from a rejection")
	}
	if told := decisionNotices(t, fx, otherID, author.member); told != "FUELING RETURNED 1 1 1" {
		t.Fatal("notice of the returned fueling", told)
	}
	returns := base + "mine/returns/list"
	returnNotice := checkMyReturn(t, fx, call, author, driver, returns, otherID, returned["reason"].(string))
	if len(call(outsider, foreign+"mine/returns/list", map[string]any{"notice_id": returnNotice}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("foreign notice opened a return")
	}
	call(author, foreign+"mine/returns/list", empty, 404, "NOT_FOUND", "")
	if _, err := x.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET revoked_at=clock_timestamp() WHERE id=$1`, owner.session); err != nil {
		t.Fatal(err)
	}
	call(owner, queue, empty, 401, "UNAUTHENTICATED", "")
	call(owner, path+"decide", reject, 401, "UNAUTHENTICATED", "")
	secondPath := base + otherID + "/review/decide"
	call(owner, secondPath, cmd("OPEN", 1), 401, "UNAUTHENTICATED", "")
	if _, err := x.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET revoked_at=clock_timestamp() WHERE family_id=$1`, x.syncFixtureState.person.auth.Session.FamilyID); err != nil {
		t.Fatal(err)
	}
	call(author, mine, empty, 401, "UNAUTHENTICATED", "")
	call(author, returns, empty, 401, "UNAUTHENTICATED", "")
}
