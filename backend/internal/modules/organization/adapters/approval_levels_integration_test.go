//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	fuelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

type levelsFixture struct {
	expenseState
	router   chi.Router
	base     string
	signed   meterIntakeHTTPFixture
	document *openapi3.T
	purchase *int
}

func approvalLevelsFixture(t *testing.T) levelsFixture {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test location")
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(source), "../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Fiscal: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: fx.f.RuntimePool(t, 6), Accounts: fx.accounts}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	return levelsFixture{expenseState: x, router: router, base: base, document: document, purchase: new(int),
		signed: meterIntakeHTTPFixture{syncFixtureState: x.syncFixtureState, server: server, path: base + "/sync/operations"}}
}

func (x levelsFixture) as(t *testing.T, role, scope string) matrixPerson {
	t.Helper()
	p := matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, p, role, scope, "ACTIVE")
	return p
}

func (x levelsFixture) call(t *testing.T, p matrixPerson, path string, body map[string]any, status int, code, permission string) map[string]any {
	t.Helper()
	return matrixCall(t, x.deviceFixtureState, x.router, p, x.base+path, body, status, code, permission, nil)
}

func (x levelsFixture) valid(t *testing.T, schema string, value map[string]any) map[string]any {
	t.Helper()
	if err := x.document.Components.Schemas[schema].Value.VisitJSON(value); err != nil {
		t.Fatal("the answer violates its contract", schema, err)
	}
	return value
}

func (x levelsFixture) limits(t *testing.T, revision, second, third int64) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "policy_revision": revision, "second_from_centavos": second, "third_from_centavos": third}
}

func (x levelsFixture) decision(t *testing.T, kind string, sequence int) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind}
	if kind == "RETURN" || kind == "REJECT" {
		body["reason"] = "Synthetic wrong receipt"
	}
	return body
}

// fueling records one purchase and opens its review.
func (x levelsFixture) fueling(t *testing.T, opener matrixPerson, paid string) string {
	t.Helper()
	*x.purchase++ // Another volume each time, so that no two look repeated.
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), func(e, p map[string]any) {
		missing("Synthetic paper note")(e, p)
		p["quantity"], p["paid_total"], p["unit_price"], p["unit_price_text"] = strconv.Itoa(20000+*x.purchase*5000), paid, nil, nil
	})
	if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
		t.Fatal("fueling refused", ack.Result(), ack.Code())
	}
	id := op.Snapshot().Entity.ID
	x.call(t, opener, "/fuelings/"+id+"/review/decide", x.decision(t, "OPEN", 1), 200, "", "")
	return id
}

func (x levelsFixture) approvals(t *testing.T, p matrixPerson, id string) (state string, required, given int, open bool) {
	t.Helper()
	view := x.valid(t, "EnterpriseFuelingReviewView", x.call(t, p, "/fuelings/"+id+"/review/read", map[string]any{}, 200, "", ""))
	state = view["state"].(string)
	value, ok := view["approvals"].(map[string]any)
	if !ok {
		return state, 0, 0, false
	}
	if n, ok := value["required"].(float64); ok {
		required = int(n)
	}
	return state, required, len(value["given"].([]any)), value["open_to_you"].(bool)
}

// EMP-APPR-002, B-BR-EMP-746: who sets the limits, and what a limit may be.
func TestApprovalLimitsPolicyThroughCompanyHTTP(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx := x.deviceFixtureState
	owner, finance, auditor, unit := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "AUDITOR", "ORG"), x.as(t, "ADMIN", "UNIT")
	read, save := "/approvals/policy/read", "/approvals/policy/save"
	empty := map[string]any{}
	if got := x.valid(t, "EnterpriseApprovalPolicy", x.call(t, owner, read, empty, 200, "", "")); got["policy_revision"] != float64(0) || got["default_levels"] != float64(1) || got["second_from_centavos"] != float64(0) || got["third_from_centavos"] != float64(0) || len(got) != 4 {
		t.Fatal("a company without limits", got)
	}
	for _, p := range []matrixPerson{finance, auditor, unit} {
		x.call(t, p, read, empty, 403, "FORBIDDEN", "org.settings.manage")
		x.call(t, p, save, x.limits(t, 0, 100, 0), 403, "FORBIDDEN", "org.settings.manage")
	}
	x.call(t, owner, read, map[string]any{"unit": "all"}, 400, "MALFORMED", "")
	for _, pair := range [][2]int64{{0, 100}, {100, 100}, {200, 100}, {-1, 0}, {100, -1}, {1_000_000_000_001, 0}, {1, 1_000_000_000_001}, {0, 0}} {
		x.call(t, owner, save, x.limits(t, 0, pair[0], pair[1]), 422, "VALIDATION_FAILED", "")
	}
	for _, field := range []string{"policy_revision", "second_from_centavos", "third_from_centavos"} {
		body := x.limits(t, 0, 100, 200)
		delete(body, field)
		x.call(t, owner, save, body, 422, "VALIDATION_FAILED", "")
	}
	first := x.limits(t, 0, 30000, 90000)
	if got := x.valid(t, "EnterpriseApprovalPolicySaved", x.call(t, owner, save, first, 200, "", "")); got["policy_revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("limits not saved", got)
	}
	if got := x.call(t, owner, save, first, 200, "", ""); got["policy_revision"] != float64(1) || got["replayed"] != true {
		t.Fatal("the change did not replay", got)
	}
	reused := x.limits(t, 0, 40000, 90000)
	reused["operation_id"] = first["operation_id"]
	x.call(t, owner, save, reused, 409, "OPERATION_ID_REUSED", "")
	x.call(t, owner, save, x.limits(t, 0, 40000, 90000), 409, "CONFLICT", "")
	x.call(t, owner, save, x.limits(t, 1, 30000, 90000), 422, "VALIDATION_FAILED", "")
	// Two people with the same page: one of them wins.
	statuses := make(chan int, 2)
	var wait sync.WaitGroup
	for _, second := range []int64{35000, 36000} {
		body := x.limits(t, 1, second, 90000)
		wait.Add(1)
		go func() {
			defer wait.Done()
			statuses <- levelsPost(x.router, owner, x.base+save, body)
		}()
	}
	wait.Wait()
	if a, b := <-statuses, <-statuses; min(a, b) != 200 || max(a, b) != 409 {
		t.Fatal("two changes over one revision", a, b)
	}
	got := x.valid(t, "EnterpriseApprovalPolicy", x.call(t, owner, read, empty, 200, "", ""))
	if got["policy_revision"] != float64(2) || got["changed_at"] == nil {
		t.Fatal("limits in force", got)
	}
	var versions, audited int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_approval_policies WHERE org_id=$1),(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='review.approval_policy.changed' AND target_id=$1)`, fx.scope.OrgID().String()).Scan(&versions, &audited); err != nil || versions != 2 || audited != 2 {
		t.Fatal("versions", versions, audited, err)
	}
	for _, statement := range []string{`UPDATE org_approval_policies SET second_centavos=1`, `DELETE FROM org_approval_policies`, `TRUNCATE org_approval_policies`} {
		if err := unitSchemaExec(t, fx.legalFixtureState, statement); err == nil {
			t.Fatal("the versions accept", statement)
		}
	}
}

func levelsPost(router chi.Router, p matrixPerson, path string, body map[string]any) int {
	status, _ := levelsAnswer(router, p, path, body)
	return status
}

func levelsAnswer(router chi.Router, p matrixPerson, path string, body map[string]any) (int, string) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, ""
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", p.csrf)
	r.AddCookie(p.cookie)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// B-BR-EMP-747..748: above a limit the cost waits for other people, each of
// them once, and counts only after the last one.
func TestApprovalLevelsOfAFuelingThroughCompanyHTTP(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	owner, finance, approver, one := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG"), matrixNewPerson(t, fx, x.router)
	// This one approves only what happens with one vehicle.
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'APPROVER','ASSET',$4,$5,$6,'Synthetic approver of one vehicle')`,
		org, onboardingID(t), one.member, x.vehicle.AssetID, time.Now().UTC(), fx.member); err != nil {
		t.Fatal(err)
	}
	fuelingRightsSince(t, fx.f, org, time.Hour)
	decide := func(p matrixPerson, id string, body map[string]any, status int, code, permission string) map[string]any {
		t.Helper()
		return x.call(t, p, "/fuelings/"+id+"/review/decide", body, status, code, permission)
	}
	save := func(revision, second, third int64) {
		t.Helper()
		x.call(t, owner, "/approvals/policy/save", x.limits(t, revision, second, third), 200, "", "")
	}
	expect := func(p matrixPerson, id, state string, required, given int, open bool) {
		t.Helper()
		if s, r, g, o := x.approvals(t, p, id); s != state || r != required || g != given || o != open {
			t.Fatalf("approvals of %s: %s %d %d %v, want %s %d %d %v", id, s, r, g, o, state, required, given, open)
		}
	}
	approved := func(id string) (n int) {
		t.Helper()
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2 AND kind='APPROVE'`, org, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Without limits nothing changes for a company.
	plain := x.fueling(t, finance, "95000")
	expect(finance, plain, "IN_REVIEW", 0, 0, false)
	if got := x.valid(t, "EnterpriseFuelingReviewResult", decide(finance, plain, x.decision(t, "APPROVE", 2), 200, "", "")); got["state"] != "APPROVED" || got["approval_step"] != nil {
		t.Fatal("one approval did not close a cost without limits", got)
	}
	save(0, 30000, 90000)
	expect(finance, plain, "APPROVED", 0, 0, false)

	// One centavo below the limit needs one person; the limit itself needs two.
	below := x.fueling(t, finance, "29999")
	expect(finance, below, "IN_REVIEW", 0, 0, false)
	if got := decide(finance, below, x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("below the limit", got)
	}
	exact := x.fueling(t, finance, "30000")
	expect(finance, exact, "IN_REVIEW", 2, 0, true)
	expect(one, exact, "IN_REVIEW", 2, 0, true)
	step := x.decision(t, "APPROVE", 2)
	step["reason"] = "Receipt checked"
	if got := x.valid(t, "EnterpriseFuelingReviewResult", decide(finance, exact, step, 200, "", "")); got["state"] != "IN_REVIEW" || got["sequence"] != float64(2) || got["approval_step"] != float64(1) || got["replayed"] != false {
		t.Fatal("first approval", got)
	}
	if got := decide(finance, exact, step, 200, "", ""); got["approval_step"] != float64(1) || got["replayed"] != true {
		t.Fatal("the first approval did not replay", got)
	}
	reused := x.decision(t, "APPROVE", 2)
	reused["operation_id"] = step["operation_id"]
	decide(finance, exact, reused, 409, "OPERATION_ID_REUSED", "")
	if approved(exact) != 0 {
		t.Fatal("the first approval counted the cost")
	}
	expect(finance, exact, "IN_REVIEW", 2, 1, false)
	expect(one, exact, "IN_REVIEW", 2, 1, false)
	expect(approver, exact, "IN_REVIEW", 2, 1, true)
	decide(finance, exact, x.decision(t, "APPROVE", 2), 409, "SELF_APPROVAL", "")
	decide(one, exact, x.decision(t, "APPROVE", 2), 403, "FORBIDDEN", "fuel.fueling.review")
	if got := x.valid(t, "EnterpriseFuelingReviewResult", decide(approver, exact, x.decision(t, "APPROVE", 2), 200, "", "")); got["state"] != "APPROVED" || got["sequence"] != float64(3) || got["approval_step"] != nil {
		t.Fatal("last approval", got)
	}
	expect(owner, exact, "APPROVED", 0, 1, false)
	if got := decide(finance, exact, step, 200, "", ""); got["approval_step"] != float64(1) || got["replayed"] != true {
		t.Fatal("the first approval did not replay after the last one", got)
	}

	// Three people at the higher limit.
	high := x.fueling(t, owner, "90000")
	for i, p := range []matrixPerson{one, finance} {
		if got := decide(p, high, x.decision(t, "APPROVE", 2), 200, "", ""); got["approval_step"] != float64(i+1) {
			t.Fatal("step", i+1, got)
		}
	}
	expect(approver, high, "IN_REVIEW", 3, 2, true)
	if got := decide(approver, high, x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("third approval", got)
	}

	// Any reviewer may still return it, and a corrected version starts again.
	returned := x.fueling(t, finance, "45000")
	decide(finance, returned, x.decision(t, "APPROVE", 2), 200, "", "")
	decide(one, returned, x.decision(t, "RETURN", 2), 200, "", "")
	expect(finance, returned, "RETURNED", 0, 1, false)
	correct := func(revision int, paid string) {
		t.Helper()
		op := syncHTTPOperation(t, fx, x.source.EnrollmentID, func(raw map[string]any) {
			raw["type"] = "fueling.correct"
			raw["entity"] = map[string]any{"type": "fueling", "id": returned, "expected_revision": revision}
			raw["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			raw["payload"] = map[string]any{"quantity": "48000", "paid_total": paid, "fill": "PARTIAL", "receipt_document_id": nil}
		})
		if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("correction refused", ack.Result(), ack.Code())
		}
	}
	correct(1, "44000")
	decide(approver, returned, x.decision(t, "OPEN", 4), 200, "", "")
	expect(finance, returned, "IN_REVIEW", 2, 0, true)
	if got := decide(finance, returned, x.decision(t, "APPROVE", 5), 200, "", ""); got["approval_step"] != float64(1) {
		t.Fatal("the new version did not start again", got)
	}
	decide(approver, returned, x.decision(t, "RETURN", 5), 200, "", "")
	correct(2, "20000")
	decide(approver, returned, x.decision(t, "OPEN", 7), 200, "", "")
	expect(finance, returned, "IN_REVIEW", 0, 0, false)
	if got := decide(finance, returned, x.decision(t, "APPROVE", 8), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("a corrected amount below the limit", got)
	}

	// The limits in force at the last approval count. Without limits, a cost
	// that one person approved still needs another one to close.
	open := x.fueling(t, finance, "31000")
	decide(finance, open, x.decision(t, "APPROVE", 2), 200, "", "")
	save(1, 30000, 31000)
	expect(approver, open, "IN_REVIEW", 3, 1, true)
	save(2, 0, 0)
	expect(approver, open, "IN_REVIEW", 2, 1, true)
	decide(finance, open, x.decision(t, "APPROVE", 2), 409, "SELF_APPROVAL", "")
	if got := decide(approver, open, x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("a removed limit", got)
	}

	// approval_levels_default holds for every amount.
	settings := x.call(t, owner, "/settings/read", map[string]any{}, 200, "", "")
	values := settings["values"].(map[string]any)
	values["approval_levels_default"] = 2
	x.call(t, owner, "/settings/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": settings["revision"], "values": values, "reason": "Two people approve every cost"}, 200, "", "")
	if got := x.call(t, owner, "/approvals/policy/read", map[string]any{}, 200, "", ""); got["default_levels"] != float64(2) {
		t.Fatal("default approvals", got)
	}
	small := x.fueling(t, finance, "100")
	expect(finance, small, "IN_REVIEW", 2, 0, true)

	// Two people and the same person at the same time.
	results := make(chan int, 3)
	var wait sync.WaitGroup
	for _, p := range []matrixPerson{finance, finance, approver} {
		body := x.decision(t, "APPROVE", 2)
		wait.Add(1)
		go func() {
			defer wait.Done()
			results <- levelsPost(x.router, p, x.base+"/fuelings/"+small+"/review/decide", body)
		}()
	}
	wait.Wait()
	accepted := 0
	for range 3 {
		if status := <-results; status == 200 {
			accepted++
		} else if status != 409 {
			t.Fatal("concurrent approval", status)
		}
	}
	var steps int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_approval_steps WHERE org_id=$1 AND source_id=$2`, org, small).Scan(&steps); err != nil || accepted != 2 || steps != 1 || approved(small) != 1 {
		t.Fatal("concurrent approvals", accepted, steps, approved(small), err)
	}
	for _, statement := range []string{`UPDATE org_approval_steps SET step=2`, `DELETE FROM org_approval_steps`, `TRUNCATE org_approval_steps`} {
		if err := unitSchemaExec(t, fx.legalFixtureState, statement); err == nil {
			t.Fatal("the steps accept", statement)
		}
	}
}

// B-BR-EMP-725, 747: a right that was passed on does not turn one person into
// two. Neither the giver nor a substitute adds to an approval the other gave.
func TestApprovalLevelsThroughADelegation(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	helper, another, one := matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'APPROVER','ASSET',$4,$5,$6,'Synthetic approver of one vehicle')`,
		org, onboardingID(t), one.member, x.vehicle.AssetID, time.Now().UTC(), fx.member); err != nil {
		t.Fatal(err)
	}
	fuelingRightsSince(t, fx.f, org, time.Hour)
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 30000, 0), 200, "", "")
	give := func(from, to matrixPerson, role string) string {
		t.Helper()
		var source string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND role=$3`, org, from.member, role).Scan(&source); err != nil {
			t.Fatal(err)
		}
		return x.call(t, from, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": to.member, "role": role, "scope": "ORG", "target_id": org,
			"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "")["id"].(string)
	}
	fromFinance := give(finance, helper, "FINANCE")
	give(finance, another, "FINANCE")
	approve := func(p matrixPerson, id string, status int, code, delegation string) {
		t.Helper()
		body, permission := x.decision(t, "APPROVE", 2), ""
		if code == "FORBIDDEN" {
			permission = "fuel.fueling.review"
		}
		x.call(t, p, "/fuelings/"+id+"/review/decide", body, status, code, permission)
		if status != 200 {
			return
		}
		var used string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(delegation_id::text,'') FROM org_audit_events WHERE org_id=$1 AND operation_id=$2 AND actor_id=$3`, org, body["operation_id"], p.account).Scan(&used); err != nil || used != delegation {
			t.Fatal("the audit names another delegation", used, delegation, err)
		}
	}
	expect := func(p matrixPerson, id, state string, given int, open bool) {
		t.Helper()
		if s, _, g, o := x.approvals(t, p, id); s != state || g != given || o != open {
			t.Fatalf("approvals of %s: %s %d %v, want %s %d %v", id, s, g, o, state, given, open)
		}
	}
	// The giver approved: a substitute with that right adds nothing.
	giver := x.fueling(t, owner, "30100")
	approve(finance, giver, 200, "", "")
	expect(helper, giver, "IN_REVIEW", 1, false)
	approve(helper, giver, 403, "FORBIDDEN", "")
	// It may still send the record back, as every reviewer may.
	x.call(t, helper, "/fuelings/"+giver+"/review/decide", x.decision(t, "RETURN", 2), 200, "", "")

	// The substitute approved: neither the giver nor another substitute adds.
	taken := x.fueling(t, owner, "30200")
	approve(helper, taken, 200, "", fromFinance)
	expect(finance, taken, "IN_REVIEW", 1, false)
	expect(another, taken, "IN_REVIEW", 1, false)
	approve(finance, taken, 409, "SELF_APPROVAL", "")
	approve(another, taken, 403, "FORBIDDEN", "")
	expect(approver, taken, "IN_REVIEW", 1, true)
	approve(approver, taken, 200, "", "")
	expect(owner, taken, "APPROVED", 1, false)

	// The approver of one vehicle gives a later approval only by a right over
	// the company that was passed on, and only from who has no part yet.
	fromApprover := give(approver, one, "APPROVER")
	later := x.fueling(t, owner, "30300")
	approve(finance, later, 200, "", "")
	expect(one, later, "IN_REVIEW", 1, true)
	approve(one, later, 200, "", fromApprover)
	expect(owner, later, "APPROVED", 1, false)
	blocked := x.fueling(t, owner, "30400")
	approve(approver, blocked, 200, "", "")
	expect(one, blocked, "IN_REVIEW", 1, false)
	approve(one, blocked, 403, "FORBIDDEN", "")
	second := give(finance, one, "FINANCE")
	expect(one, blocked, "IN_REVIEW", 1, true)
	approve(one, blocked, 200, "", second)

	// A direct expense follows the same rule.
	op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) { p["paid_total"], p["company_amount"] = "40000", "40000" })
	ack, err := x.processDirect(t, x.syncFixtureState, op)
	x.directAccepted(t, op, ack, err)
	path := "/expenses/" + op.Snapshot().Entity.ID + "/review/decide"
	x.call(t, owner, path, x.decision(t, "OPEN", 1), 200, "", "")
	x.call(t, helper, path, x.decision(t, "APPROVE", 2), 200, "", "")
	x.call(t, finance, path, x.decision(t, "APPROVE", 2), 409, "SELF_APPROVAL", "")
	x.call(t, another, path, x.decision(t, "APPROVE", 2), 403, "FORBIDDEN", "exp.expense.review")
	if got := x.call(t, one, path, x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("a right passed on by somebody else", got)
	}

	// The database refuses it for an image that does not know the steps.
	held := x.fueling(t, owner, "30500")
	approve(finance, held, 200, "", "")
	var refused *pgconn.PgError
	if err := x.earlierImage(t)(helper, held); !errors.As(err, &refused) || refused.Code != "23514" || refused.ConstraintName != "org_approval_levels" {
		t.Fatal("a substitute of who approved closed the review", err)
	}
	if err := x.earlierImage(t)(approver, held); err != nil {
		t.Fatal("another person cannot close the review", err)
	}
}

// earlierImage approves as an application image without the levels does.
func (x levelsFixture) earlierImage(t *testing.T) func(p matrixPerson, id string) error {
	t.Helper()
	fx := x.deviceFixtureState
	catalog, err := audit.NewCatalog(fuelpg.ReviewAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	pool := fx.f.RuntimePool(t, 2)
	store := fuelpg.ReviewStore{Pool: pool, Audit: auditpg.NewStore(pool, catalog), Periods: reviewpg.PeriodGate{},
		Authority: orgpg.FuelingReviewAuthority{Memberships: fx.store.Memberships, Roles: fx.store.Roles, Capabilities: fx.flags, Structure: &orgpg.ResourceStructure{Kind: orgpg.FuelingReviewStructure, Pool: pool}}}
	return func(p matrixPerson, id string) error {
		_, _, err := store.WriteReview(t.Context(), fx.scope, orgapp.CompanyActor{AccountID: p.account, SessionID: p.session}, p.member, id, onboardingID(t), fuelapp.ReviewInput{Kind: review.Approve, ExpectedSequence: 2})
		return err
	}
}

// The database holds the rule for an application image that does not know the
// levels: it cannot approve alone what needs two people.
func TestApprovalLevelsHoldForAnEarlierImage(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx := x.deviceFixtureState
	owner, finance := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG")
	fuelingRightsSince(t, fx.f, fx.scope.OrgID().String(), time.Hour)
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 30000, 0), 200, "", "")
	high, low := x.fueling(t, owner, "30000"), x.fueling(t, owner, "29999")
	earlier := x.earlierImage(t)
	approve := func(id string) error { return earlier(finance, id) }
	var refused *pgconn.PgError
	if err := approve(high); !errors.As(err, &refused) || refused.Code != "23514" || refused.ConstraintName != "org_approval_levels" {
		t.Fatal("an earlier image approved alone", err)
	}
	if err := approve(low); err != nil {
		t.Fatal("an earlier image cannot approve below the limit", err)
	}
	if state, required, given, open := x.approvals(t, finance, high); state != "IN_REVIEW" || required != 2 || given != 0 || !open {
		t.Fatal("the refused approval left something", state, required, given, open)
	}
}

// A direct expense follows the amount the company pays.
func TestApprovalLevelsOfAnExpenseThroughCompanyHTTP(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx := x.deviceFixtureState
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 1000, 0), 200, "", "")
	expense := func(paid, company string) string {
		t.Helper()
		op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) { p["paid_total"], p["company_amount"] = paid, company })
		ack, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, ack, err)
		id := op.Snapshot().Entity.ID
		x.call(t, finance, "/expenses/"+id+"/review/decide", x.decision(t, "OPEN", 1), 200, "", "")
		return id
	}
	read := func(p matrixPerson, id string) map[string]any {
		t.Helper()
		return x.valid(t, "EnterpriseExpenseReviewView", x.call(t, p, "/expenses/"+id+"/review/read", map[string]any{}, 200, "", ""))
	}
	share := expense("5000", "999")
	if view := read(finance, share); view["approvals"] != nil {
		t.Fatal("the employee's share reached the company's limit", view["approvals"])
	}
	if got := x.call(t, finance, "/expenses/"+share+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("below the limit", got)
	}
	id := expense("5000", "1000")
	path := "/expenses/" + id + "/review/decide"
	step := x.decision(t, "APPROVE", 2)
	if got := x.valid(t, "EnterpriseExpenseReviewResult", x.call(t, finance, path, step, 200, "", "")); got["state"] != "IN_REVIEW" || got["sequence"] != float64(2) || got["revision"] != float64(1) || got["approval_step"] != float64(1) {
		t.Fatal("first approval", got)
	}
	if got := x.call(t, finance, path, step, 200, "", ""); got["replayed"] != true || got["approval_step"] != float64(1) {
		t.Fatal("the first approval did not replay", got)
	}
	x.call(t, finance, path, x.decision(t, "APPROVE", 2), 409, "SELF_APPROVAL", "")
	if a := read(finance, id)["approvals"].(map[string]any); a["required"] != float64(2) || len(a["given"].([]any)) != 1 || a["open_to_you"] != false {
		t.Fatal("approvals of the person who approved", a)
	}
	if a := read(approver, id)["approvals"].(map[string]any); a["open_to_you"] != true {
		t.Fatal("approvals of another person", a)
	}
	if got := x.valid(t, "EnterpriseExpenseReviewResult", x.call(t, approver, path, x.decision(t, "APPROVE", 2), 200, "", "")); got["state"] != "APPROVED" || got["sequence"] != float64(3) {
		t.Fatal("last approval", got)
	}
	if a := read(owner, id)["approvals"].(map[string]any); a["required"] != nil || len(a["given"].([]any)) != 1 {
		t.Fatal("the first approval left the history", a)
	}
	var steps int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_approval_steps WHERE source_kind='EXPENSE'`).Scan(&steps); err != nil || steps != 1 {
		t.Fatal("steps", steps, err)
	}
}

// A failed upgrade changes nothing, records under review stay as they were
// and the previous image accepts the new head.
func TestApprovalLevelsUpgradeKeepsReviews(t *testing.T) {
	const migration = "000349_organization_approval_levels.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	fuelingRightsSince(t, f, x.scope.OrgID().String(), time.Hour)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), missing("Synthetic paper note"))
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 0, 0)
	image := func() string {
		t.Helper()
		var v string
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(r) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r),(SELECT jsonb_agg(to_jsonb(r) ORDER BY expense_id,sequence) FROM org_expense_review_entries r))::text`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := image()
	dsn := migratorRole(t, f, "_levels", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON organizations,org_audit_events,org_memberships,org_employee_identities TO $role;GRANT TRIGGER ON org_fueling_review_entries,org_expense_review_entries TO $role
 ;GRANT SELECT ON org_settings_heads,org_settings_versions TO $role;GRANT EXECUTE ON FUNCTION org_sync_keep_history(),org_asset_text_valid(text,integer,boolean),org_sync_review_employee_canonical(uuid,uuid) TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('org_approval_policies') IS NULL AND to_regclass('org_approval_steps') IS NULL AND to_regprocedure('org_review_levels_guard()') IS NULL
 AND NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='org_review_levels')`).Scan(&clean); err != nil || !clean {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000349" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM org_approval_policies) AND NOT EXISTS(SELECT 1 FROM org_approval_steps)`).Scan(&clean); err != nil || !clean || image() != before {
		t.Fatal("the upgrade changed a stored review", err)
	}
}
