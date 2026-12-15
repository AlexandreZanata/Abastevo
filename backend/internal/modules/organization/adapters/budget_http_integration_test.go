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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// VAL-14. Two independent reviews compete for a single remaining amount.
// Both the accepted cost and the rejected attempt use the actual company
// gateway, audit ledger and scoped runtime login.
func TestBudgetPostingSerializesApprovalsThroughCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{77}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	finance := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, finance, "FINANCE", "ORG", "ACTIVE")
	auditor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	const lines = "/budgets/lines/list"
	const create = "/budgets/lines/create"
	call := func(path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+path, body, status, code, "", nil)
	}
	list := func() []any { t.Helper(); return call(lines, map[string]any{}, 200, "")["lines"].([]any) }
	now := x.declaredNow(t)
	day := now.In(time.FixedZone("synthetic", -4*3600))
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.Format(time.DateOnly), "period_end": day.AddDate(0, 0, 1).Format(time.DateOnly), "dimension": "ORGANIZATION", "limit_centavos": "1250"}
	matrixCall(t, fx, router, auditor, base+create, body, 403, "FORBIDDEN", "budg.budget.manage", nil)
	if got := call(create, body, 200, ""); got["replayed"] != false {
		t.Fatal("line not created")
	}
	if got := call(create, body, 200, ""); got["replayed"] != true {
		t.Fatal("creation did not replay")
	}
	body["limit_centavos"] = "5000"
	call(create, body, 409, "OPERATION_ID_REUSED")
	body["operation_id"] = onboardingID(t)
	body["dimension"] = "ASSET"
	body["target_id"] = onboardingID(t)
	call(create, body, 404, "NOT_FOUND")
	body["target_id"] = x.vehicle.AssetID
	body["limit_centavos"] = "01"
	call(create, body, 422, "VALIDATION_FAILED")
	if len(list()) != 1 {
		t.Fatal("duplicate or invalid budget persisted")
	}
	type attempt struct {
		actor matrixPerson
		path  string
		body  map[string]any
	}
	attempts := []attempt{}
	for i, actor := range []matrixPerson{owner, finance} {
		op := x.directOp(t, x.syncFixtureState, now.Add(time.Duration(i)*time.Microsecond), nil)
		ack, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, ack, err)
		path := "/expenses/" + op.Snapshot().Entity.ID + "/review/decide"
		call(path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "decision": "OPEN"}, 200, "")
		attempts = append(attempts, attempt{actor, path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "decision": "APPROVE"}})
	}
	if line := list()[0].(map[string]any); line["pending_centavos"] != "2500" || line["available_centavos"] != "1250" {
		t.Fatal("pending amount affected capacity")
	}
	type outcome struct {
		a      attempt
		status int
	}
	start := make(chan struct{})
	done := make(chan outcome, 2)
	for _, a := range attempts {
		raw, err := json.Marshal(a.body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+a.path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.AddCookie(a.actor.cookie)
		req.Header.Set("X-CSRF", a.actor.csrf)
		go func() {
			<-start
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			done <- outcome{a, w.Code}
		}()
	}
	close(start)
	one, two := <-done, <-done
	if two.status == 200 {
		one, two = two, one
	}
	if one.status != 200 || two.status != 409 {
		t.Fatal("unexpected last-capacity result", one.status, two.status)
	}
	replay := matrixCall(t, fx, router, one.a.actor, base+one.a.path, one.a.body, 200, "", "", nil)
	if replay["replayed"] != true {
		t.Fatal("approval did not replay")
	}
	matrixCall(t, fx, router, two.a.actor, base+two.a.path, two.a.body, 409, "BUDGET_EXCEEDED", "", nil)
	if line := list()[0].(map[string]any); line["available_centavos"] != "0" || line["consumed_centavos"] != "1250" || line["pending_centavos"] != "1250" || line["held_centavos"] != "0" {
		t.Fatal("capacity did not reconcile")
	}
	var n int
	if err := fx.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2", fx.scope.OrgID().String(), two.a.body["operation_id"]).Scan(&n); err != nil || n != 0 {
		t.Fatal("refusal retained audit", err)
	}
	fuel := x.op(t, x.syncFixtureState, x.declaredNow(t), nil)
	receipt, err := x.process(t, x.syncFixtureState, fuel)
	x.accepted(t, fuel, receipt, err, 0, 1)
	path := "/fuelings/" + fuel.Snapshot().Entity.ID + "/review/decide"
	call(path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "decision": "OPEN"}, 200, "")
	call(path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "decision": "APPROVE"}, 409, "BUDGET_EXCEEDED")
	body["limit_centavos"] = "0"
	body["category"] = "TOLL"
	call(create, body, 200, "")
	if len(list()) != 2 {
		t.Fatal("asset line not created")
	}
	page := call(lines, map[string]any{"limit": 1}, 200, "")
	if page["next_cursor"] == "" {
		t.Fatal("missing continuation")
	}
	next := call(lines, map[string]any{"limit": 1, "cursor": page["next_cursor"]}, 200, "")
	first := page["lines"].([]any)[0].(map[string]any)
	last := next["lines"].([]any)[0].(map[string]any)
	if next["next_cursor"] != "" || first["line_id"] == last["line_id"] {
		t.Fatal("repeated line")
	}
	if first["dimension"] != "ASSET" {
		first = last
	}
	if first["available_centavos"] != "-1250" || first["over_committed"] != true || first["pending_centavos"] != "1250" {
		t.Fatal("historical balance or category scope")
	}

	// Exact reporting days and record tags, independent of the current scope.
	body["operation_id"] = onboardingID(t)
	body["dimension"] = "UNIT"
	body["target_id"] = x.unit
	body["period_start"] = day.AddDate(0, 0, -1).Format(time.DateOnly)
	body["period_end"] = day.Format(time.DateOnly)
	call(create, body, 200, "")
	body["operation_id"] = onboardingID(t)
	body["dimension"] = "EMPLOYEE"
	body["target_id"] = x.syncFixtureState.person.employee
	body["period_start"] = day.Format(time.DateOnly)
	body["period_end"] = day.AddDate(0, 0, 1).Format(time.DateOnly)
	call(create, body, 200, "")
	all := list()
	if len(all) != 4 {
		t.Fatal("missing independent lines")
	}
	for _, v := range all {
		line := v.(map[string]any)
		if line["dimension"] == "UNIT" && (line["consumed_centavos"] != "0" || line["pending_centavos"] != "0") {
			t.Fatal("exclusive end day counted")
		}
		if line["dimension"] == "EMPLOYEE" && line["consumed_centavos"] != "1250" {
			t.Fatal("employee line lost stored author")
		}
	}

	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	otherBase := "/v1/orgs/" + other.scope.OrgID().String()
	matrixCall(t, fx, router, owner, otherBase+lines, map[string]any{}, 404, "NOT_FOUND", "", nil)
	outsider := owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	matrixCall(t, fx, router, outsider, otherBase+create, body, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, router, outsider, otherBase+lines, map[string]any{"limit": 1, "cursor": page["next_cursor"]}, 400, "MALFORMED", "", nil)
	if got := matrixCall(t, fx, router, outsider, otherBase+lines, map[string]any{}, 200, "", "", nil); len(got["lines"].([]any)) != 0 {
		t.Fatal("foreign budget exposed")
	}
	if err := database.WithOrgTx(t.Context(), fx.f.Runtime, other.scope, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM org_budget_lines)+(SELECT count(*) FROM org_budget_facts)").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("foreign facts visible under forced RLS")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.f.Admin.Exec(t.Context(), "UPDATE company_web_sessions SET authenticated_at=clock_timestamp()-interval '16 minutes',created_at=clock_timestamp()-interval '16 minutes',expires_at=clock_timestamp()+interval '7 hours' WHERE id=$1", owner.session); err != nil {
		t.Fatal(err)
	}
	if len(list()) != 4 {
		t.Fatal("read requires fresh proof")
	}
	call(create, body, 401, "FRESH_AUTH_REQUIRED")
	if _, err := fx.f.Admin.Exec(t.Context(), "UPDATE company_web_sessions SET revoked_at=clock_timestamp() WHERE id=$1", owner.session); err != nil {
		t.Fatal(err)
	}
	call(lines, map[string]any{}, 401, "UNAUTHENTICATED")
	call(create, body, 401, "UNAUTHENTICATED")
}
