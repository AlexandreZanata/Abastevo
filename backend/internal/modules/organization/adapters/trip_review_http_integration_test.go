//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
)

// tripReviewLogin opens a company session for an existing device person
// through the composed login route.
func tripReviewLogin(t *testing.T, x tripReviewState, router chi.Router) matrixPerson {
	t.Helper()
	p := x.person
	raw, err := json.Marshal(map[string]any{"family_id": p.auth.Session.FamilyID, "access_token": p.auth.Session.AccessToken})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+"/v1/org-access/session/login", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	var result struct {
		CSRF string `json:"csrf_token"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.CSRF == "" || len(w.Result().Cookies()) != 1 {
		t.Fatal("company login of the device person failed", w.Code)
	}
	return matrixPerson{account: p.auth.Account.ID, member: p.member, employee: p.employee, cookie: w.Result().Cookies()[0], csrf: result.CSRF}
}

// EMP-TRIP-004 through the actual composed company routes: the queue, the
// decision context and one decision, with the bounded refusals of
// B-BR-EMP-345 (FORBIDDEN, SELF_APPROVAL, CONFLICT, VALIDATION_FAILED,
// OPERATION_ID_REUSED, NOT_FOUND) and an unchanged private state on refusal.
func TestTripReviewThroughComposedCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := tripReviewFixture(t)
	router := chi.NewRouter()
	runtimeAccounts := *x.accounts
	runtimeAccounts.Store = accountpg.NewPGStore(x.f.Runtime)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{29}, 32), Pool: x.f.Runtime, Accounts: &runtimeAccounts}); err != nil {
		t.Fatal("actual trip review composition failed", err)
	}
	fx := x.deviceFixtureState
	owner, auditor := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	d, at := x.assignedDriver(t)
	trip, _ := x.completed(t, d, at)
	x.submitted(t, d, trip, at.Add(90*time.Minute))
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org + "/trips"
	call := func(actor matrixPerson, path string, body any, want int, code, key string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, actor, path, body, want, code, key, nil)
	}
	driver := handoverLogin(t, d, router)
	mine := base + "/mine/" + trip + "/review/read"
	checkOwn := func(state, reason string, revision, sequence int) {
		t.Helper()
		result := call(driver, mine, map[string]any{}, 200, "", "")
		if len(result) != 7 || result["trip_id"] != trip || result["review_state"] != state || result["revision"] != float64(revision) ||
			result["sequence"] != float64(sequence) || result["reason"] != reason || result["data_mode"] != "SYNTHETIC" || result["recorded_at"] == nil {
			t.Fatal("wrong author projection or private field leak", state)
		}
	}
	checkOwn("SUBMITTED", "", 1, 1)
	call(driver, base+"/"+trip+"/review/read", map[string]any{}, 403, "FORBIDDEN", "trip.trip.review")
	call(driver, mine, map[string]any{"membership_id": owner.member}, 400, "MALFORMED", "")
	call(driver, "/v1/orgs/"+onboardingID(t)+"/trips/mine/"+trip+"/review/read", map[string]any{}, 404, "NOT_FOUND", "")
	call(driver, base+"/mine/"+onboardingID(t)+"/review/read", map[string]any{}, 404, "NOT_FOUND", "")
	call(driver, base+"/mine/not-a-trip/review/read", map[string]any{}, 404, "NOT_FOUND", "")
	call(auditor, mine, map[string]any{}, 403, "FORBIDDEN", "trip.trip.start")
	other := handoverLogin(t, x.driver(t), router)
	call(other, mine, map[string]any{}, 404, "NOT_FOUND", "")
	items, _ := call(owner, base+"/review/list", map[string]any{"limit": 10}, 200, "", "")["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["trip_id"] != trip || items[0].(map[string]any)["review_state"] != "SUBMITTED" {
		t.Fatal("review queue", items)
	}
	read := call(owner, base+"/"+trip+"/review/read", map[string]any{}, 200, "", "")
	history, _ := read["history"].([]any)
	if read["review_state"] != "SUBMITTED" || read["operational_state"] != "COMPLETED" || read["revision"] != float64(1) || len(history) != 1 || read["finished_at"] == nil || read["data_mode"] != "SYNTHETIC" {
		t.Fatal("decision context", read)
	}
	for _, private := range []string{"reading", "missing_reading_reason", "run_clock", "unit_id", "cost_centre_id"} {
		if _, ok := read[private]; ok {
			t.Fatal("the decision context exposed a private trip field", private)
		}
	}
	decision := func(revision any, kind, reason, op string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": op, "revision": revision, "decision": kind, "reason": reason}
	}
	decide := base + "/" + trip + "/review/decide"
	for _, path := range []string{base + "/review/list", base + "/" + trip + "/review/read"} {
		call(auditor, path, map[string]any{}, 403, "FORBIDDEN", "trip.trip.review")
	}
	call(auditor, decide, decision(1, "APPROVE", "", onboardingID(t)), 403, "FORBIDDEN", "trip.trip.review")
	call(owner, decide, decision(1, "RETURN", "", onboardingID(t)), 422, "VALIDATION_FAILED", "")
	call(owner, decide, decision(1, "RETURN", " 　 ", onboardingID(t)), 422, "VALIDATION_FAILED", "")
	call(owner, decide, decision(1, "OPEN", "", onboardingID(t)), 422, "VALIDATION_FAILED", "")
	call(owner, decide, decision(2, "APPROVE", "", onboardingID(t)), 409, "CONFLICT", "")
	call(owner, decide, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "decision": "APPROVE", "reason": ""}, 400, "MALFORMED", "")
	call(owner, "/v1/orgs/"+onboardingID(t)+"/trips/"+trip+"/review/decide", decision(1, "APPROVE", "", onboardingID(t)), 404, "NOT_FOUND", "")
	call(owner, base+"/"+onboardingID(t)+"/review/read", map[string]any{}, 404, "NOT_FOUND", "")
	op := onboardingID(t)
	returned := call(owner, decide, decision(1, "RETURN", "Informe o motivo da parada", op), 200, "", "")
	if returned["review_state"] != "RETURNED" || returned["replayed"] != false || returned["revision"] != float64(1) || returned["reason"] != "Informe o motivo da parada" {
		t.Fatal("returned decision", returned)
	}
	replay := call(owner, decide, decision(1, "RETURN", "Informe o motivo da parada", op), 200, "", "")
	if replay["replayed"] != true || replay["recorded_at"] != returned["recorded_at"] || replay["review_state"] != "RETURNED" {
		t.Fatal("replayed decision", replay)
	}
	call(owner, decide, decision(1, "RETURN", "Synthetic other reason", op), 409, "OPERATION_ID_REUSED", "")
	// B-BR-EMP-845: the retry and the refused decisions tell nothing.
	if told := decisionNotices(t, fx, trip, driver.member); told != "TRIP RETURNED 1 1 1" {
		t.Fatal("notice of the returned trip", told)
	}
	call(owner, decide, decision(1, "APPROVE", "", onboardingID(t)), 409, "CONFLICT", "")
	if entries, audits := x.history(t, x.scope, trip); entries != "SUBMIT:SUBMITTED:1,OPEN:IN_REVIEW:1,RETURN:RETURNED:1" || audits != 1 {
		t.Fatal("HTTP decision history", entries, audits)
	}
	checkOwn("RETURNED", "Informe o motivo da parada", 1, 3)
	returns := base + "/mine/returns/list"
	returnNotice := checkMyReturn(t, fx, call, driver, other, returns, trip, "Informe o motivo da parada")
	call(auditor, returns, map[string]any{}, 403, "FORBIDDEN", "trip.trip.start")
	resubmit := x.submitOp(t, d, trip, 1, at.Add(95*time.Minute), nil)
	for range 2 {
		ack, err := x.process(t, d, resubmit)
		if err != nil || ack.Snapshot().EntityRevision == nil || *ack.Snapshot().EntityRevision != 2 {
			t.Fatal("resubmission or replay failed")
		}
	}
	checkOwn("SUBMITTED", "", 2, 4)
	if len(call(driver, returns, map[string]any{"notice_id": returnNotice}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("stale notice opened a trip")
	}
	call(owner, decide, decision(2, "REJECT", "Registro incompleto", onboardingID(t)), 200, "", "")
	checkOwn("REJECTED", "Registro incompleto", 2, 6)
	if told := decisionNotices(t, fx, trip, driver.member); told != "TRIP RETURNED 1 1 1, TRIP REJECTED 1 1 1" {
		t.Fatal("notices of the two decisions", told)
	}
	call(other, mine, map[string]any{}, 404, "NOT_FOUND", "")
	if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE account_session_families SET revoked_at=clock_timestamp() WHERE id=$1`, d.person.auth.Session.FamilyID); err != nil {
		t.Fatal(err)
	}
	call(driver, mine, map[string]any{}, 401, "UNAUTHENTICATED", "")
	call(driver, returns, map[string]any{}, 401, "UNAUTHENTICATED", "")

	// The ADMIN author holds trip.trip.review and still cannot decide its own trip.
	own, _ := x.completed(t, x.syncFixtureState, at.Add(2*time.Hour))
	x.submitted(t, x.syncFixtureState, own, at.Add(3*time.Hour+30*time.Minute))
	admin := tripReviewLogin(t, x, router)
	call(admin, base+"/"+own+"/review/decide", decision(1, "APPROVE", "", onboardingID(t)), 409, "SELF_APPROVAL", "")
	if read := call(admin, base+"/"+own+"/review/read", map[string]any{}, 200, "", ""); read["review_state"] != "SUBMITTED" {
		t.Fatal("the author's read after a refused self-approval", read["review_state"])
	}
	if approved := call(owner, base+"/"+own+"/review/decide", decision(1, "APPROVE", "", onboardingID(t)), 200, "", ""); approved["review_state"] != "APPROVED" {
		t.Fatal("independent approval", approved)
	}
	if told := decisionNotices(t, fx, own, admin.member); told != "" {
		t.Fatal("an approval told its author", told)
	}
	if result := call(admin, base+"/mine/"+own+"/review/read", map[string]any{}, 200, "", ""); result["review_state"] != "APPROVED" || result["reason"] != "" {
		t.Fatal("missing independent approval")
	}
}
