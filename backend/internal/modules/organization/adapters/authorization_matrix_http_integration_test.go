//go:build integration

package adapters_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type matrixRoute struct {
	permission, path string
	fresh, write     bool
}

// These expectations are literal policy examples, independent of the catalog
// implementation. The independent versioned PSV supplies every role's cell outcome.
var matrixRepresentatives = []matrixRoute{
	{"org.ownership.transfer", "/ownership-transfer/propose", true, true},
	{"org.ownership.respond", "/ownership-transfer/read", true, false},
	{"auth.role.assign", "/roles/list", true, false},
	{"auth.delegation.manage", "/delegations/list", true, false},
	{"idn.credential.manage", "/memberships/{membership_id}/devices/list", true, false},
	{"idn.employee.manage", "/employees/matches", false, false},
	{"idn.employee.read", "/employees/list", false, false},
	{"idn.invitation.manage", "/invitations/list", true, false},
	{"idn.membership.manage", "/memberships/{membership_id}/read", true, false},
	{"org.legal_entity.manage", "/legal-entities/list", false, false},
	{"org.settings.manage", "/settings/change", true, true},
	{"fiscal.document.approve", "/fiscal/archive/hold", true, false},
	{"fiscal.document.read", "/fiscal/archive/list", false, false},
	{"fiscal.ledger.manage", "/fiscal/overview/read", false, false},
	{"fiscal.ledger.read", "/fiscal/accountant/income", false, false},
	{"org.settings.read", "/settings/read", false, false},
	{"org.structure.manage", "/units/list", false, false},
	{"fleet.asset.manage", "/fleet/assets/create", true, true},
	{"fleet.asset.assign", "/fleet/assets/{asset_id}/assignments/create", true, true},
	{"fleet.reservation.manage", "/fleet/assets/{asset_id}/reservations/request", true, true},
	{"fleet.asset.read", "/fleet/assets/list", false, false},
	{"meter.reading.correct", "/sync/reviews/meter-readings/list", false, false},
	{"check.template.manage", "/checklists/templates/list", false, false},
	{"trip.trip.read", "/trips/list", false, false},
	{"trip.trip.review", "/trips/review/list", false, false},
	{"trip.trip.close_for_other", "/trips/open/list", false, false},
	{"trip.mission.manage", "/missions/list", false, false},
	{"trip.trip.start", "/missions/mine/list", false, false},
	{"check.incident.manage", "/incidents/reports/list", false, false},
	{"check.incident.report", "/incidents/reports/mine", false, false},
	{"exp.expense.read", "/expenses/mine/list", false, false},
	{"exp.expense.record", "/expenses/{expense_id}/mine/resubmit", false, true},
	{"exp.expense.review", "/expenses/review/list", false, false},
	{"back.support.approve", "/support/list", false, false},
	{"budg.budget.manage", "/budgets/lines/list", false, false},
	{"fleet.supplier.manage", "/fleet/suppliers/list", false, false},
	{"fin.payment.record", "/reimbursements/list", false, false},
	{"fin.period.close", "/finance/periods/list", false, false},
	{"fin.period.reopen", "/finance/periods/{period}/reopen", true, true},
	{"doc.document.attach", "/documents/uploads/create", false, true},
	{"doc.document.view_content", "/documents/{document_id}/content/access", false, false},
	{"rpt.export.run", "/reports/exports/list", true, false},
	{"gps.track.read", "/trips/{trip_id}/track/read", false, false},
	{"gps.geofence.manage", "/tracking/geofences/list", false, false},
	{"gps.location.read_live", "/trips/{trip_id}/location/live/read", false, false},
	{"route.plan.manage", "/routes/plans/read", false, false},
	{"audit.event.read", "/audit/events/list", false, false},
	{"find.finding.read", "/intelligence/findings/list", false, false},
	{"find.finding.resolve", "/intelligence/findings/review/list", false, false},
	{"kpi.dashboard.read", "/intelligence/kpis/overview", false, false},
	{"maint.plan.manage", "/maintenance/plans/list", false, false},
	{"maint.request.create", "/maintenance/requests/mine", false, false},
	{"maint.workorder.manage", "/maintenance/work-orders/list", false, false},
	{"maint.workorder.review", "/maintenance/work-orders/review/list", false, false},
	{"org.group.manage", "/consolidation/grants/list", true, false},
	{"stock.movement.record", "/stock/movements/list", false, false},
	{"stock.tank.manage", "/stock/tanks/list", false, false},
	{"agree.agreement.manage", "/station-agreements/list", false, false},
	{"agree.authorization.issue", "/fueling-authorizations/list", false, false},
	{"data.key.manage", "/data/keys/list", true, false},
	{"data.usage.read", "/data/usage/read", false, false},
	{"fuel.fueling.amend", "/fuelings/{fueling_id}/void", true, true},
	{"fuel.fueling.read", "/fuelings/{fueling_id}/mine/read", false, false},
	{"fuel.fueling.review", "/fuelings/{fueling_id}/review/read", false, false},
	{"import.batch.run", "/integrations/connections/{connection_id}/fuel-card/preview", true, true},
	{"integ.connection.manage", "/integrations/connections/list", false, false},
	{"subs.plan.manage", "/subscriptions/vehicles/select", true, true},
	{"subs.plan.read", "/subscriptions/plan/read", false, false},
	{"org.lifecycle.manage", "/lifecycle/open-items", true, false},
}

func matrixOracle(t *testing.T) ([]string, map[string]map[string]string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("authorization test location unavailable")
	}
	directory := filepath.Join(filepath.Dir(source), "../../../../../contracts/testdata/enterprise")
	file, err := os.Open(filepath.Join(directory, "authorization-catalog-v12.psv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		t.Fatal("authorization oracle header absent")
	}
	header := strings.Split(scanner.Text(), "|")
	wantHeader := "permission|OWNER|ADMIN|FLEET_MANAGER|SUPERVISOR|FINANCE|APPROVER|DRIVER|OPERATIONS_STAFF|AUDITOR|STATION_ADMIN|STATION_MANAGER|STATION_ATTENDANT|DATA_MANAGER"
	if strings.Join(header, "|") != wantHeader {
		t.Fatal("independent authorization role vector drift")
	}
	cells := map[string]map[string]string{}
	for scanner.Scan() {
		parts := strings.Split(scanner.Text(), "|")
		if len(parts) != len(header) || parts[0] == "" || cells[parts[0]] != nil {
			t.Fatal("invalid independent authorization row")
		}
		cells[parts[0]] = map[string]string{}
		for i, role := range header[1:] {
			cell := parts[i+1]
			if cell != "-" && cell != "O" && cell != "S" && !strings.HasPrefix(cell, "O:") && !strings.HasPrefix(cell, "S:") {
				t.Fatal("unknown independent authorization cell")
			}
			cells[parts[0]][role] = cell
		}
	}
	if scanner.Err() != nil || len(cells) != 93 {
		t.Fatal("authorization oracle must cover all 93 keys")
	}
	var inventory struct {
		Version            int    `json:"schema_version"`
		Roles              string `json:"roles_version"`
		PermissionsVersion string `json:"permissions_version"`
		Permissions        []struct {
			Permission, Status string
			Representative     string `json:"representative_route"`
			OperationType      string `json:"operation_type"`
			OperationSchema    int64  `json:"operation_schema"`
		} `json:"permissions"`
	}
	raw, err := os.ReadFile(filepath.Join(directory, "authorization-routes-v1.json"))
	if err != nil || json.Unmarshal(raw, &inventory) != nil || inventory.Version != 1 || inventory.Roles != "org-roles-v1" || inventory.PermissionsVersion != "org-permissions-v12" || len(inventory.Permissions) != 93 {
		t.Fatal("independent route inventory unavailable or invalid")
	}
	routed := map[string]string{}
	signed := 0
	for _, entry := range inventory.Permissions {
		if entry.Status == "ROUTED" {
			routed[entry.Permission] = entry.Representative
		}
		if entry.Status == "SIGNED_OPERATION" {
			signed++
			if entry.Permission != "meter.reading.record" || entry.OperationType != "meter.reading.record" || entry.OperationSchema != 1 || entry.Representative != "POST /v1/orgs/{org_id}/sync/operations" {
				t.Fatal("signed producer descriptor and independent inventory disagree")
			}
		}
	}
	if len(routed) != len(matrixRepresentatives) || signed != 1 {
		t.Fatal("new routed permission lacks runtime matrix coverage")
	}
	for _, entry := range matrixRepresentatives {
		if routed[entry.permission] != "POST /v1/orgs/{org_id}"+entry.path || cells[entry.permission] == nil {
			t.Fatal("representative request and independent inventory disagree")
		}
	}
	var roles []string
	for _, role := range header[1:] {
		if !strings.HasPrefix(role, "STATION_") {
			roles = append(roles, role)
		}
	}
	if len(roles) != 10 {
		t.Fatal("ordinary current-source role applicability drift")
	}
	return roles, cells
}

type matrixPerson struct {
	account, member, employee, session string
	cookie                             *http.Cookie
	csrf                               string
}

func matrixNewPerson(t *testing.T, fx deviceFixtureState, router chi.Router) matrixPerson {
	t.Helper()
	key, err := fx.accounts.CreateKeyAccount(t.Context(), "synmatrix"+onboardingID(t)[:8])
	if err != nil {
		t.Fatal(err)
	}
	proof, err := fx.accounts.LoginWithKey(t.Context(), key.Key)
	if err != nil {
		t.Fatal(err)
	}
	employee, member := teamDriver(t, fx.legalFixtureState, proof.Account.ID)
	raw, err := json.Marshal(map[string]any{"family_id": proof.Session.FamilyID, "access_token": proof.Session.AccessToken})
	if err != nil {
		t.Fatal("synthetic login encoding")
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
		t.Fatal("normal source-backed company login failed")
	}
	var session string
	if err := fx.f.Runtime.QueryRow(t.Context(), `SELECT id::text FROM company_web_sessions WHERE account_id=$1 ORDER BY created_at DESC LIMIT 1`, proof.Account.ID).Scan(&session); err != nil {
		t.Fatal(err)
	}
	return matrixPerson{proof.Account.ID, member, employee, session, w.Result().Cookies()[0], result.CSRF}
}

func matrixAssign(t *testing.T, fx deviceFixtureState, actor matrixPerson, role, scope, state string) {
	t.Helper()
	org := fx.scope.OrgID().String()
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, actor.member); err != nil {
		t.Fatal(err)
	}
	if state == "NONE" {
		return
	}
	from, to := time.Now().UTC(), any(nil)
	if state == "EXPIRED" {
		// Migration183 refuses fabricated retroactive intervals. Provision a
		// genuine finite period, then let the actual database clock expire it.
		to = from.Add(200 * time.Millisecond)
	}
	target := org
	if scope == "SELF" {
		target = actor.member
	}
	if scope == "UNIT" {
		// EMP-AUTH-006: the organization's first operating unit.
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_units WHERE org_id=$1 ORDER BY created_at,id LIMIT 1`, org).Scan(&target); err != nil {
			t.Fatal(err)
		}
	}
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,valid_to,assigned_by,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'Synthetic authorization matrix')`, org, onboardingID(t), actor.member, role, scope, target, from, to, fx.member); err != nil {
		t.Fatal(err)
	}
	if state == "EXPIRED" {
		if _, err := fx.f.Runtime.Exec(t.Context(), `SELECT pg_sleep(GREATEST(0,EXTRACT(epoch FROM ($1::timestamptz-clock_timestamp())))+0.001)`, to); err != nil {
			t.Fatal("actual finite authority interval did not expire")
		}
	}
}

func matrixPrivateState(t *testing.T, fx deviceFixtureState) string {
	t.Helper()
	var value string
	// Session last-seen and admission counters are deliberately excluded. This
	// snapshot checks private business/source effects on every refused request.
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array(
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_memberships x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_expenses x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,review_item_id) FROM org_held_costs x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_sync_review_resolutions x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,expense_id,sequence) FROM org_expense_review_entries x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_reimbursement_entries x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_advance_entries x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,expense_id,version) FROM org_expense_splits x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,expense_id,version,line) FROM org_expense_split_parts x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id,version) FROM org_expense_categories x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,expense_id,revision) FROM org_expense_category_choices x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_payable_entries x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,payable_id,position) FROM org_payable_lines x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_budget_lines x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,revision) FROM org_budget_overrun_policies x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_budget_exceptions x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id,line_id) FROM org_budget_exception_lines x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_suppliers x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,fueling_id,revision) FROM org_fueling_place_links x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_fueling_imports x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,import_id,line_number) FROM org_fueling_import_lines x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,import_id) FROM org_fueling_import_reversals x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_fueling_amendments x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,amendment_id) FROM org_fueling_amendment_ends x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,revision) FROM org_approval_policies x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_approval_steps x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_tenures x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,request_id,revision) FROM org_support_events x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_support_operator_grants x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_role_assignments x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_delegations x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,employee_id) FROM org_employee_profiles x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,employee_id) FROM org_driver_profiles x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,revision) FROM org_settings_versions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,transfer_id) FROM org_ownership_transfers x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_categories x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_assets x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,position) FROM org_asset_tanks x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,tank_position,product) FROM org_asset_tank_products x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,position) FROM org_asset_expected x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,started_at) FROM org_asset_unit_allocations x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,revision) FROM org_asset_revisions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_assignments x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_asset_assignment_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_reservations x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_blocks x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_asset_reservation_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_asset_implement_attachments x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_asset_attachment_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_asset_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_checklist_templates x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,template_id,version) FROM org_checklist_template_versions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,template_id,version,position) FROM org_checklist_template_items x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,template_id,version,category_id,asset_id) FROM org_checklist_template_targets x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,template_id,revision) FROM org_checklist_policy_revisions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_checklist_template_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_meters x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_meter_segments x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_meter_readings x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_meter_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_sync_operations x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_sync_acknowledgements x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_sync_effects x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_sync_review_items x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,review_item_id) FROM org_meter_held_readings x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_sync_review_resolutions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,period_month) FROM org_finance_periods x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,period_month,revision) FROM org_finance_period_transitions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_documents x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,document_id,target_kind,target_id) FROM org_document_links x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_export_jobs x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,trip_id,sequence) FROM org_trip_review_entries x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,trip_id,revision) FROM org_trip_amendments x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,trip_id) FROM org_trip_closures x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_trip_missions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,mission_id,revision) FROM org_trip_mission_transitions x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_trip_mission_commands x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_incident_reports x),
	 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,report_id,revision) FROM org_incident_report_transitions x),
	 (SELECT count(*) FROM org_sensitive_access_events),
	 (SELECT count(*) FROM org_audit_events), (SELECT count(*) FROM org_settings_commands),
	 (SELECT count(*) FROM org_ownership_commands), (SELECT count(*) FROM org_role_commands))::text`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

// matrixCall expects no detail in a refusal, or exactly the one that permission
// names: a permission key, or "field:CODE" for another registered detail.
func matrixCall(t *testing.T, fx deviceFixtureState, router chi.Router, actor matrixPerson, path string, body any, want int, code, permission string, edit func(*http.Request)) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal("synthetic matrix request encoding")
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	if actor.cookie != nil {
		r.AddCookie(actor.cookie)
		r.Header.Set("X-CSRF", actor.csrf)
	}
	if edit != nil {
		edit(r)
	}
	before := ""
	if want >= 400 {
		before = matrixPrivateState(t, fx)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
		t.Fatalf("source authorization %s: status %d, want %d; code %s", path, w.Code, want, code)
	}
	var result map[string]any
	if json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal("invalid matrix response JSON")
	}
	if want >= 400 {
		if before != matrixPrivateState(t, fx) {
			t.Fatal("refused HTTP request changed private source state")
		}
		errorValue, ok := result["error"].(map[string]any)
		if !ok || errorValue["code"] != code {
			t.Fatal("incorrect bounded authorization error code", errorValue["code"], code)
		}
		if len(result) != 1 || len(errorValue) != 4 || errorValue["message"] != "Organization request unavailable or refused" || errorValue["trace_id"] != "" {
			t.Fatal("authorization error is not the exact safe public envelope")
		}
		details, ok := errorValue["details"].([]any)
		if !ok || permission == "" && len(details) != 0 || permission != "" && len(details) != 1 {
			t.Fatal("authorization refusal carries unapproved private details")
		}
		field, key, named := strings.Cut(permission, ":")
		if !named {
			field, key = "permission", permission
		}
		if permission != "" {
			detail, ok := details[0].(map[string]any)
			if !ok || len(detail) != 2 || detail["field"] != field || detail["code"] != key {
				t.Fatal("permission detail is not the exact registered-key envelope")
			}
		}
		for _, forbidden := range []string{"Synthetic", actor.member, actor.employee, actor.account, "token_", "secret", "source_authority"} {
			if forbidden != "" && strings.Contains(w.Body.String(), forbidden) {
				t.Fatal("refusal disclosed private authority or resource data")
			}
		}
		if permission != "" && !strings.Contains(w.Body.String(), `"code":"`+key+`"`) {
			t.Fatal("permission refusal omitted the exact registered key")
		}
	}
	return result
}

func TestAuthorizationMatrixActualCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	roles, oracle := matrixOracle(t)
	fx := devicesFixture(t)
	grantEmployeeTables(t, fx.legalFixtureState)
	_ = attachmentStore(t, fx.legalFixtureState) // Real ordinary Fleet grants; no fake authority or records.
	grantChecklistTables(t, fx.legalFixtureState)
	grantMissionTables(t, fx.legalFixtureState)
	fx.f.GrantMeterReviews(t)
	periodGrant(t, fx.f)
	exportGrant(t, fx)
	tripReviewGrants(t, fx.f)
	incidentGrants(t, fx.f)
	grantF6Tables(t, fx.f)
	grantF7AgreementTables(t, fx.f)
	// EMP-GPS-012: one recorded track of a trip authored by another member of
	// the organization's first unit, through the real signed intake.
	tracked := trackingFixtureOn(t, tripFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, fx))))
	tracked.recordedTrack(t)
	trackReadGrants(t, tracked)
	fuelings := fuelingFixtureOn(t, tracked.selfIntakeState, nil)
	fueling := fuelings.op(t, fuelings.syncFixtureState, fuelings.declaredNow(t), nil)
	ack, err := fuelings.process(t, fuelings.syncFixtureState, fueling)
	fuelings.accepted(t, fueling, ack, err, 0, 1)
	fuelingID := fueling.Snapshot().Entity.ID
	// This direct expense belongs to the signed author. An otherwise
	// permitted correction by any matrix actor must hide it as NOT_FOUND.
	expenses := expenseFixtureFrom(t, fuelings)
	direct := expenses.directOp(t, expenses.syncFixtureState, expenses.declaredNow(t), nil)
	receipt, err := expenses.processDirect(t, expenses.syncFixtureState, direct)
	expenses.directAccepted(t, direct, receipt, err)
	expenseID := direct.Snapshot().Entity.ID
	roleSQL := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_settings_commands,org_role_commands TO "+roleSQL+"; GRANT SELECT,INSERT,UPDATE ON org_ownership_transfers,identity_rate_windows TO "+roleSQL); err != nil {
		t.Fatal(err)
	}
	fx.f.GrantMembershipAccessCommands(t)
	var super, bypass, login bool
	if err := fx.f.Runtime.QueryRow(t.Context(), `SELECT rolsuper,rolbypassrls,rolcanlogin FROM pg_roles WHERE rolname=current_user`).Scan(&super, &bypass, &login); err != nil || super || bypass || !login {
		t.Fatal("matrix requires an ordinary NOSUPERUSER/NOBYPASSRLS runtime login")
	}
	router := chi.NewRouter()
	// The existing fixture service provisions accounts as setup only. Every
	// dispatch proof, including account/family validation, uses the ordinary pool.
	runtimeAccounts := *fx.accounts
	runtimeAccounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Fiscal: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{53}, 32), Pool: fx.f.Runtime, Accounts: &runtimeAccounts}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	target, stranger := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	other := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	org, otherOrg := fx.scope.OrgID().String(), other.scope.OrgID().String()
	base := "/v1/orgs/" + org
	conn, card := matrixCardPreviewSource(t, fx, router, owner, base)
	// The content representative targets one owner-authored stored document:
	// SELF (S) content cells are refused on another member's document.
	ownerDocument := matrixStoredDocument(t, fx, router, owner)
	// The assignment representative targets one ACTIVE asset allocated to a
	// second unit, so a grant scoped to the first unit never covers it.
	matrixAsset := matrixAssignableAsset(t, fx, router, owner)
	allowed, denied, exercised := 0, 0, 0
	for roleIndex, role := range roles {
		t.Run(role, func(t *testing.T) {
			actor := matrixNewPerson(t, fx, router)
			matrixAssign(t, fx, actor, role, "ORG", "ACTIVE")
			proposalID := ""
			body := func(entry matrixRoute) any {
				switch entry.permission {
				case "org.ownership.transfer":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target_membership_id": target.member, "step_down_to_admin": true}
				case "org.ownership.respond":
					return map[string]any{"transfer_id": proposalID}
				case "idn.employee.manage":
					return map[string]any{"display_name": "Synthetic matrix candidate"}
				case "fiscal.document.approve":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "document_id": onboardingID(t), "action": "PLACE", "reason": "TAX_AUDIT", "expected_hold_revision": 0}
				case "fiscal.document.read":
					return map[string]any{"month": "2026-01"}
				case "fiscal.ledger.read":
					return map[string]any{"from": "2026-01", "to": "2026-12"}
				case "org.settings.manage":
					var revision int64
					var values []byte
					if err := fx.f.Admin.QueryRow(t.Context(), `SELECT h.revision,v.settings_values FROM org_settings_heads h JOIN org_settings_versions v ON(v.org_id,v.revision)=(h.org_id,h.revision) WHERE h.org_id=$1`, org).Scan(&revision, &values); err != nil {
						t.Fatal(err)
					}
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "values": json.RawMessage(values), "reason": "Synthetic authorization matrix change"}
				case "fleet.asset.manage":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "IMPLEMENT", "name": "Synthetic matrix implement", "fleet_number": "MATRIX-" + strconv.Itoa(roleIndex), "usage_basis": "DISTANCE", "category": map[string]any{"new_label": "Synthetic matrix implements"}}
				case "exp.expense.record":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "category": "TOLL", "payer": "EMPLOYEE", "paid_centavos": "1250", "company_centavos": "1250"}
				case "fin.period.reopen":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "reason": "Synthetic matrix reopening"}
				case "fleet.asset.assign":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "ADDITIONAL", "employee_ids": []string{target.employee}}
				case "fleet.reservation.manage":
					// REQUESTED windows may overlap: every allowed role requests one.
					start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "starts_at": start.Format(time.RFC3339Nano), "ends_at": start.Add(time.Hour).Format(time.RFC3339Nano), "purpose": "Synthetic matrix reservation"}
				case "doc.document.attach":
					return matrixDocumentDeclaration(t)
				case "fuel.fueling.amend":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "reason": "Synthetic matrix void", "fuel_entered_tank": false}
				case "subs.plan.manage":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "subscription_id": onboardingID(t), "keep_active": []string{matrixAsset}}
				case "import.batch.run":
					return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "source_account_id": card,
						"csv": "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n" + onboardingID(t) + ",,2026-01-05T10:00:00Z,BRL,97351\n"}
				case "route.plan.manage":
					return map[string]any{"owner_kind": "TRIP", "owner_id": tracked.trip}
				default:
					return map[string]any{}
				}
			}
			// Each role reopens its own synthetic month, locked by the owner first.
			month := fmt.Sprintf("2019-%02d", roleIndex+1)
			path := func(entry matrixRoute, organization string) string {
				return "/v1/orgs/" + organization + strings.NewReplacer("{membership_id}", target.member, "{period}", month, "{document_id}", ownerDocument, "{asset_id}", matrixAsset, "{trip_id}", tracked.trip, "{fueling_id}", fuelingID, "{expense_id}", expenseID, "{connection_id}", conn).Replace(entry.path)
			}
			for _, entry := range matrixRepresentatives {
				if entry.permission == "org.ownership.respond" && proposalID == "" {
					v := matrixCall(t, fx, router, owner, base+"/ownership-transfer/propose", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target_membership_id": actor.member, "step_down_to_admin": true}, 200, "", "", nil)
					proposalID = v["transfer"].(map[string]any)["transfer_id"].(string)
				}
				cell := oracle[entry.permission][role]
				if entry.permission == "fin.period.reopen" && strings.HasPrefix(cell, "O") {
					matrixCall(t, fx, router, owner, base+"/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "", nil)
				}
				want, code, key := 200, "", ""
				if entry.permission == "fleet.asset.manage" || entry.permission == "fleet.asset.assign" || entry.permission == "fleet.reservation.manage" || entry.permission == "doc.document.attach" {
					want = 201
				}
				// Fleet's S cells cover only assets assigned to the member, never
				// the organization list representative, and neither does a trip S cell
				// (own trips have their own routes, B-BR-EMP-704). No creator or other record
				// fact substitutes for SELF. A SELF content cell is refused on
				// another member's document. A DRIVER's own-trips track cell is
				// refused on another member's trip (EMP-GPS-012).
				if cell == "-" || (entry.permission == "fleet.asset.read" || entry.permission == "trip.trip.read") && strings.HasPrefix(cell, "S") || entry.permission == "doc.document.view_content" && strings.HasPrefix(cell, "S") || (entry.permission == "gps.track.read" || entry.permission == "gps.location.read_live") && strings.HasPrefix(cell, "S") {
					want, code, key = 403, "FORBIDDEN", entry.permission
					denied++
				} else if strings.HasPrefix(cell, "O") || (entry.permission == "doc.document.attach" || entry.permission == "trip.trip.start" || entry.permission == "check.incident.report" || entry.permission == "maint.request.create" || entry.permission == "exp.expense.read" || entry.permission == "exp.expense.record" || entry.permission == "fuel.fueling.read") && strings.HasPrefix(cell, "S") {
					// A SELF attach cell covers exactly the member's own new document;
					// a trip.trip.start cell covers the member's own mission list; a
					// SELF report cell the member's own report list (EMP-CHECK-003).
					allowed++
				} else {
					t.Fatal("new SELF descriptor needs explicit delivered business-resource cases")
				}
				if (entry.permission == "exp.expense.record" || entry.permission == "fuel.fueling.read") && want == 200 {
					want, code = 404, "NOT_FOUND"
				}
				if entry.permission == "fuel.fueling.amend" && want == 200 {
					// An authorized member reaches a fueling nobody approved yet.
					want, code = 409, "CONFLICT"
				}
				if entry.permission == "fiscal.document.approve" && want == 200 {
					// An authorized member reaches a document that nobody stored.
					want, code = 404, "NOT_FOUND"
				}
				if entry.permission == "subs.plan.manage" && want == 200 {
					// No paid term is provisioned in this permission matrix. The
					// focused downgrade test supplies one and verifies selection.
					want, code = 404, "NOT_FOUND"
				}
				exercised++
				t.Run("in-scope/"+entry.permission, func(t *testing.T) {
					v := matrixCall(t, fx, router, actor, path(entry, org), body(entry), want, code, key, nil)
					if entry.permission == "org.ownership.transfer" && want == 200 {
						proposalID = v["transfer"].(map[string]any)["transfer_id"].(string)
					}
				})
			}
			if role == "ADMIN" {
				t.Run("admin-cannot-assign-owner", func(t *testing.T) {
					matrixCall(t, fx, router, actor, base+"/roles/assign", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "membership_id": target.member, "role": "OWNER", "scope": "ORG", "target_id": org, "reason": "Synthetic forbidden owner promotion"}, 403, "FORBIDDEN", "auth.role.assign", nil)
				})
			}
			for _, variant := range []string{"missing-proof", "expired-proof", "bad-origin", "bad-csrf", "other-organization", "suspended-membership", "ended-assignment", "expired-assignment", "stale-authentication", "capability-off", "suspended-organization", "self-scope", "unit-scope"} {
				if (variant == "self-scope" || variant == "unit-scope") && role == "OWNER" {
					continue
				} // OWNER/SELF and OWNER/UNIT are not persistable source states.
				if variant == "suspended-membership" {
					if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='SUSPENDED',suspension_origin='MANAGER',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, actor.member); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "ended-assignment" {
					matrixAssign(t, fx, actor, role, "ORG", "NONE")
				}
				if variant == "expired-assignment" {
					matrixAssign(t, fx, actor, role, "ORG", "EXPIRED")
				}
				if variant == "self-scope" {
					matrixAssign(t, fx, actor, role, "SELF", "ACTIVE")
				}
				if variant == "unit-scope" {
					matrixAssign(t, fx, actor, role, "UNIT", "ACTIVE")
				}
				if variant == "stale-authentication" {
					if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, actor.session); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "expired-proof" {
					if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '9 hours',created_at=created_at-interval '9 hours',last_seen_at=last_seen_at-interval '9 hours',expires_at=expires_at-interval '9 hours' WHERE id=$1`, actor.session); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "capability-off" {
					var revision int64
					if err := fx.f.Admin.QueryRow(t.Context(), `SELECT revision FROM org_capabilities WHERE org_id=$1 AND capability='organizations'`, org).Scan(&revision); err != nil {
						t.Fatal(err)
					}
					if _, err := fx.flags.Set(t.Context(), fx.scope, cap.Actor{AccountID: owner.account}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", ExpectedRevision: revision, Enabled: false}); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "suspended-organization" {
					if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE organizations SET state='SUSPENDED',suspension_reason='SECURITY',revision=revision+1 WHERE org_id=$1`, org); err != nil {
						t.Fatal(err)
					}
				}
				for _, entry := range matrixRepresentatives {
					t.Run(variant+"/"+entry.permission, func(t *testing.T) {
						want, code, key := 200, "", ""
						if entry.permission == "doc.document.attach" {
							want = 201
						}
						if oracle[entry.permission][role] == "-" || (entry.permission == "fleet.asset.read" || entry.permission == "trip.trip.read" || entry.permission == "doc.document.view_content" || entry.permission == "gps.track.read" || entry.permission == "gps.location.read_live") && strings.HasPrefix(oracle[entry.permission][role], "S") {
							want, code, key = 403, "FORBIDDEN", entry.permission
						}
						organization := org
						var edit func(*http.Request)
						// Write representatives run their positive effect once in the
						// in-scope cell. Every variant below must refuse a new write.
						switch variant {
						case "expired-proof":
							want, code, key = 401, "UNAUTHENTICATED", ""
						case "missing-proof":
							want, code, key = 401, "UNAUTHENTICATED", ""
							edit = func(r *http.Request) { r.Header.Del("Cookie") }
						case "bad-origin":
							want, code, key = 401, "UNAUTHENTICATED", ""
							edit = func(r *http.Request) { r.Header.Set("Origin", "https://foreign.example.invalid") }
						case "bad-csrf":
							want, code, key = 401, "UNAUTHENTICATED", ""
							edit = func(r *http.Request) { r.Header.Del("X-CSRF") }
						case "other-organization":
							want, code, key = 404, "NOT_FOUND", ""
							organization = otherOrg
						case "suspended-membership":
							want, code, key = 403, "MEMBERSHIP_SUSPENDED", ""
						case "ended-assignment", "expired-assignment":
							want, code, key = 403, "FORBIDDEN", entry.permission
						case "stale-authentication":
							if want == 200 && entry.fresh {
								want, code, key = 401, "FRESH_AUTH_REQUIRED", ""
							}
						case "capability-off":
							if want < 400 && entry.write && entry.permission != "import.batch.run" {
								want, code, key = 403, "ENTITLEMENT_REQUIRED", ""
							}
						case "suspended-organization":
							if entry.write {
								want, code, key = 403, "ORG_SUSPENDED", ""
							}
						case "self-scope":
							// A SELF-scoped assignment still covers the member's own new
							// document; every other representative needs ORG scope.
							if entry.permission != "org.ownership.respond" && !(entry.permission == "doc.document.attach" && want == 201) && !(entry.permission == "trip.trip.start" && want == 200) && !(entry.permission == "check.incident.report" && want == 200) && !(entry.permission == "maint.request.create" && want == 200) && !((entry.permission == "exp.expense.read" || entry.permission == "exp.expense.record" || entry.permission == "fuel.fueling.read") && want == 200) {
								want, code, key = 403, "FORBIDDEN", entry.permission
							}
						case "unit-scope":
							// A structural grant covers only records that carry its unit
							// (EMP-AUTH-006); the other representatives are organization-level
							// or, for assignments, an asset of another unit, so even the
							// ownership response and own documents are refused. The
							// recorded track is of a trip whose stored unit is the
							// scoped one, so an O cell covers it (EMP-GPS-012), and a
							// list of B-BR-EMP-700 opens with the member's reach. A
							// role of one unit is also passed on for that unit
							// (B-BR-EMP-721).
							reach := slices.Contains([]string{"auth.delegation.manage", "fleet.asset.read", "meter.reading.correct", "trip.trip.read", "trip.trip.review", "trip.trip.close_for_other", "trip.mission.manage", "check.incident.manage", "exp.expense.review"}, entry.permission)
							if !((reach || entry.permission == "gps.track.read" || entry.permission == "gps.location.read_live" || entry.permission == "fuel.fueling.review" || entry.permission == "fuel.fueling.amend") && want == 200) {
								want, code, key = 403, "FORBIDDEN", entry.permission
							}
						}
						if (entry.permission == "exp.expense.record" || entry.permission == "fuel.fueling.read") && want == 200 {
							want, code = 404, "NOT_FOUND"
						}
						if entry.permission == "fuel.fueling.amend" && want == 200 {
							want, code = 409, "CONFLICT"
						}
						if (entry.permission == "subs.plan.manage" || entry.permission == "fiscal.document.approve") && want == 200 {
							want, code = 404, "NOT_FOUND"
						}
						matrixCall(t, fx, router, actor, path(entry, organization), body(entry), want, code, key, edit)
					})
				}
				if variant == "suspended-membership" {
					if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='ACTIVE',suspension_origin='',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, actor.member); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "ended-assignment" || variant == "expired-assignment" || variant == "self-scope" || variant == "unit-scope" {
					matrixAssign(t, fx, actor, role, "ORG", "ACTIVE")
				}
				if variant == "stale-authentication" {
					if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at+interval '20 minutes',created_at=created_at+interval '20 minutes',expires_at=expires_at+interval '20 minutes' WHERE id=$1`, actor.session); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "expired-proof" {
					if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at+interval '9 hours',created_at=created_at+interval '9 hours',last_seen_at=last_seen_at+interval '9 hours',expires_at=expires_at+interval '9 hours' WHERE id=$1`, actor.session); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "capability-off" {
					var revision int64
					if err := fx.f.Admin.QueryRow(t.Context(), `SELECT revision FROM org_capabilities WHERE org_id=$1 AND capability='organizations'`, org).Scan(&revision); err != nil {
						t.Fatal(err)
					}
					if _, err := fx.flags.Set(t.Context(), fx.scope, cap.Actor{AccountID: owner.account}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", ExpectedRevision: revision, Enabled: true}); err != nil {
						t.Fatal(err)
					}
				}
				if variant == "suspended-organization" {
					if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE organizations SET state='ACTIVE',suspension_reason='',revision=revision+1 WHERE org_id=$1`, org); err != nil {
						t.Fatal(err)
					}
				}
			}
			// An ordinary SELF participant can inspect its own proposal, while a
			// different SELF member gets exactly the opaque not-found envelope.
			entry := matrixRepresentatives[1]
			matrixCall(t, fx, router, stranger, base+entry.path, map[string]any{"transfer_id": proposalID}, 404, "NOT_FOUND", "", nil)
			// Ended membership is terminal: use the same cookie in all next requests,
			// never fabricate restoration of that period to continue the matrix.
			if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, actor.member); err != nil {
				t.Fatal(err)
			}
			for _, entry := range matrixRepresentatives {
				t.Run("ended-membership/"+entry.permission, func(t *testing.T) {
					matrixCall(t, fx, router, actor, path(entry, org), body(entry), 404, "NOT_FOUND", "", nil)
				})
			}
			t.Run("membership-ended-personal-company-proof-retained", func(t *testing.T) {
				value := matrixCall(t, fx, router, actor, "/v1/org-access/session/read", map[string]any{}, 200, "", "", nil)
				if value["account_id"] != actor.account {
					t.Fatal("organization offboarding changed the independently owned company/account proof")
				}
			})
			// Revocation is terminal. The same previously successful cookie and
			// actual source request fail immediately when its parent family ends.
			if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE account_session_families SET revoked_at=clock_timestamp() WHERE id=(SELECT family_id FROM company_web_sessions WHERE id=$1)`, actor.session); err != nil {
				t.Fatal(err)
			}
			t.Run("parent-family-revoked-next-actual-request", func(t *testing.T) {
				matrixCall(t, fx, router, actor, path(matrixRepresentatives[1], org), body(matrixRepresentatives[1]), 401, "UNAUTHENTICATED", "", nil)
			})
			var pending string
			if err := fx.f.Admin.QueryRow(t.Context(), `SELECT state FROM org_ownership_transfers WHERE org_id=$1 AND transfer_id=$2`, org, proposalID).Scan(&pending); err != nil {
				t.Fatal(err)
			}
			if pending == "PENDING" {
				matrixCall(t, fx, router, owner, base+"/ownership-transfer/cancel", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": proposalID}, 200, "", "", nil)
			}
		})
	}
	if exercised != 690 || allowed != 261 || denied != 429 {
		t.Fatal("runtime matrix coverage drift", exercised, allowed, denied)
	}
	t.Logf("actual CompanyOnly HTTP: %d runtime cells (%d allowed/%d denied), 10 ordinary roles; station-only roles excluded; 20 permissions not yet routed; one actual signed Meter producer; Fleet S cells cover only assigned assets, never the organization list; document S cells cover only own documents; trip.trip.start S cells cover only the own mission list; incident, fueling, expense and maintenance request S cells cover only the own record or list; a UNIT-scoped grant opens only the lists filtered by its reach, no other organization-level representative nor another unit's asset", exercised, allowed, denied)
}

func matrixCardPreviewSource(t *testing.T, fx deviceFixtureState, router chi.Router, owner matrixPerson, base string) (string, string) {
	t.Helper()
	known, err := cap.NewCatalog(enterprisesuite.CapabilityCodes())
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := audit.NewCatalog(cappg.AuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	flags := cappg.NewStore(fx.f.Runtime, known, auditpg.NewStore(fx.f.Runtime, catalog))
	if _, err := flags.Set(t.Context(), fx.scope, cap.Actor{AccountID: fx.actor.AccountID}, cap.Change{
		OperationID: onboardingID(t), Capability: "integrations", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	connection, approval, card := onboardingID(t), onboardingID(t), onboardingID(t)
	if _, err := fx.f.Admin.Exec(t.Context(), `INSERT INTO org_connector_approvals
(org_id,id,revision,kind,provider_code,resource_id,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
VALUES($1,$2,1,'FUEL_CARD_STATEMENT','synthetic-card',$3,4096,3,'APPROVED','synthetic-matrix',clock_timestamp())`,
		fx.scope.OrgID().String(), approval, card); err != nil {
		t.Fatal(err)
	}
	path := base + "/integrations/connections"
	matrixCall(t, fx, router, owner, path+"/configure", map[string]any{"schema_version": 1, "operation_id": connection,
		"approval_id": approval, "approval_revision": 1, "label": "Synthetic authorization matrix"}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, path+"/"+connection+"/activate", map[string]any{"schema_version": 1,
		"operation_id": onboardingID(t), "revision": 1}, 200, "", "", nil)
	return connection, card
}

// matrixAssignableAsset creates, through the owner's actual requests, one
// ACTIVE implement allocated to a second operating unit of the organization.
func matrixAssignableAsset(t *testing.T, fx deviceFixtureState, router chi.Router, owner matrixPerson) string {
	t.Helper()
	org := fx.scope.OrgID().String()
	unit := onboardingID(t)
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_units(org_id,id,name,code,time_zone,state) VALUES($1,$2,'Synthetic matrix second unit','MATRIX2','UTC','ACTIVE')`, org, unit); err != nil {
		t.Fatal(err)
	}
	base := "/v1/orgs/" + org + "/fleet/assets"
	created := matrixCall(t, fx, router, owner, base+"/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "IMPLEMENT", "name": "Synthetic matrix assignable implement", "fleet_number": "MATRIX-ASSIGN", "usage_basis": "HOURS", "category": map[string]any{"new_label": "Synthetic matrix implements"}, "unit_id": unit}, 201, "", "", nil)
	asset := created["asset_id"].(string)
	matrixCall(t, fx, router, owner, base+"/"+asset+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "", nil)
	return asset
}
