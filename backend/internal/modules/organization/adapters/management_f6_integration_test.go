//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	mediapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func grantF6Tables(t *testing.T, f *orgtest.Fixture) {
	t.Helper()
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	stmt := `GRANT SELECT,INSERT,UPDATE ON
		org_f6_commands, org_fuel_tanks, org_fuel_tank_movements, org_fuel_tank_reconciliations,
		org_internal_fuelings, org_operating_cost_entries, org_asset_document_links,
		org_maintenance_plans, org_maintenance_occurrences, org_work_orders,
		org_compliance_items, org_fleet_components, org_parts_stock_items, org_insurance_policies,
		org_kpi_snapshots, org_price_comparisons, org_finding_settings, org_finding_runs, org_findings,
		org_report_schedules, org_recurring_and_fine_costs, org_payable_statements,
		org_retention_and_holds, org_consolidation_grants, org_custom_roles, org_voluntary_price_publications
	TO ` + role + `; GRANT USAGE ON SEQUENCE org_work_orders_number_seq TO ` + role + `;
	GRANT EXECUTE ON FUNCTION org_fueling_import_service(uuid,uuid,text,timestamptz,timestamptz) TO ` + role + `;
	GRANT SELECT ON org_imported_fuelings, org_fueling_imports, org_fueling_import_lines, org_fueling_import_reversals, org_expenses, org_expense_splits, org_expense_split_parts, org_expense_review_entries, org_fueling_review_entries, org_trip_review_entries, org_meter_reading_states, org_meter_segments, org_asset_tanks, org_fueling_warnings, org_fuelings, org_trips, org_documents, org_sync_review_items, org_sync_review_resolutions, org_meters, org_meter_readings, org_finance_periods, org_asset_unit_periods, org_asset_cost_centre_periods, org_assets, org_units, org_cost_centres TO ` + role
	if _, err := f.Admin.Exec(t.Context(), stmt); err != nil {
		t.Fatal("grant f6 tables:", err)
	}
}

func TestManagementF6EndToEndFlow(t *testing.T) {
	fx := devicesFixture(t)
	grantEmployeeTables(t, fx.legalFixtureState)
	_ = attachmentStore(t, fx.legalFixtureState)
	_ = meterStore(t, fx.legalFixtureState)
	grantChecklistTables(t, fx.legalFixtureState)
	grantMissionTables(t, fx.legalFixtureState)
	fx.f.GrantMeterReviews(t)
	fx.f.GrantMembershipAccessCommands(t)
	periodGrant(t, fx.f)
	exportGrant(t, fx)
	documentGrants(t, fx)
	grantF6Tables(t, fx.f)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_settings_commands,org_role_commands TO "+role+"; GRANT SELECT,INSERT,UPDATE ON org_ownership_transfers,identity_rate_windows TO "+role); err != nil {
		t.Fatal(err)
	}
	envReq := func(k string) string {
		v := os.Getenv(k)
		if v == "" {
			t.Fatalf("explicit disposable %s required", k)
		}
		return v
	}
	docsCfg := mediapg.StorageConfig{
		Endpoint: envReq("ANPFUEL_TEST_STORAGE_ENDPOINT"), Bucket: envReq("ANPFUEL_TEST_STORAGE_BUCKET"),
		Region: envReq("ANPFUEL_TEST_STORAGE_REGION"), AllowLoopback: true,
		Credentials: storage.Credentials{AccessKeyID: envReq("ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID"), SecretAccessKey: envReq("ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY")},
	}
	expCfg := exportStorageConfig(t)
	runtimeAccounts := *fx.accounts
	runtimeAccounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	opts := enterprisesuite.Options{
		Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{73}, 32),
		Pool: fx.f.Runtime, Accounts: &runtimeAccounts, DocumentStorage: &docsCfg, ExportStorage: expCfg,
	}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(opts)
	if err != nil {
		t.Fatal(err)
	}
	regHandlers := map[string]jobs.Handler{}
	for _, h := range handlers {
		regHandlers[h.Kind()] = h
	}
	dispatcher := &jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Handlers: regHandlers, WorkerID: "f6-worker", Kind: exportpg.BuildKind, LeaseTTL: time.Minute, RetryDelay: time.Millisecond}

	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	finance := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, finance, "FINANCE", "ORG", "ACTIVE")
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")

	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org

	var unitID string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_units WHERE org_id=$1 ORDER BY created_at,id LIMIT 1`, org).Scan(&unitID); err != nil {
		t.Fatal(err)
	}

	// 1. Create active vehicle + meter
	assetResp := matrixCall(t, fx, router, owner, base+"/fleet/assets/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "kind": "VEHICLE",
		"name": "Caminhao F6", "fleet_number": "F6-01", "plate": "F6T1234",
		"usage_basis": "DISTANCE", "category": map[string]any{"new_label": "Trucks"}, "unit_id": unitID,
		"tanks": []any{map[string]any{"role": "MAIN", "capacity_milli": "300000", "products": []string{"DIESEL_S10"}}},
	}, 201, "", "", nil)
	assetID := assetResp["asset_id"].(string)
	meterResp := matrixCall(t, fx, router, owner, base+"/fleet/assets/"+assetID+"/meters/install", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
		"opening_reading_id": onboardingID(t), "kind": "ODOMETER", "label": "Odo Principal",
		"opening_value": "10000000", "method": "TYPED",
		"occurred_at": time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339), "entry_zone": "America/Sao_Paulo", "device_offset_seconds": -10800,
	}, 201, "", "", nil)
	_ = meterResp
	matrixCall(t, fx, router, owner, base+"/fleet/assets/"+assetID+"/activate", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 2,
	}, 200, "", "", nil)

	// 2. Fuel stock: VAL-32 single-count moving average
	tankA := matrixCall(t, fx, router, owner, base+"/stock/tanks/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"name": "Tanque Matriz", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000,
	}, 200, "", "", nil)["tank"].(map[string]any)["id"].(string)

	// Purchase receipt: 100L for R$ 600.00 (60000 centavos) -> zero operating expense
	matrixCall(t, fx, router, owner, base+"/stock/movements/record", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"tank_id": tankA, "kind": "RECEIPT", "product": "DIESEL_S10", "unit": "L",
		"quantity_milli": 100000, "amount_centavos": 60000, "occurred_at": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339),
	}, 200, "", "", nil)

	// Mismatch product & overdraft rejected
	matrixCall(t, fx, router, owner, base+"/stock/movements/record", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"tank_id": tankA, "kind": "DISPENSE", "product": "ETHANOL", "asset_id": assetID, "quantity_milli": 10000,
	}, 422, "STOCK_PRODUCT_MISMATCH", "", nil)
	matrixCall(t, fx, router, owner, base+"/stock/movements/record", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"tank_id": tankA, "kind": "DISPENSE", "product": "DIESEL_S10", "asset_id": assetID, "quantity_milli": 200000,
	}, 409, "STOCK_INSUFFICIENT", "", nil)

	// Dispense 40L -> 40% of 60000 = 24000 centavos recognized once
	disp := matrixCall(t, fx, router, owner, base+"/stock/movements/record", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"tank_id": tankA, "kind": "DISPENSE", "product": "DIESEL_S10", "asset_id": assetID,
		"quantity_milli": 40000, "fill": "FULL", "occurred_at": time.Now().UTC().Add(-30 * time.Minute).Format(time.RFC3339),
	}, 200, "", "", nil)["result"].(map[string]any)["movement"].(map[string]any)
	if disp["recognized_expense_centavos"] != float64(24000) || disp["pool_quantity_after_milli"] != float64(60000) || disp["pool_value_after_centavos"] != float64(36000) {
		t.Fatal("stock moving average valuation mismatch", disp)
	}
	// Fuel from the own tank has no reading; the single tank of the vehicle is
	// not what is missing.
	consumption := matrixCall(t, fx, router, owner, base+"/intelligence/consumption/read", map[string]any{"asset_id": assetID}, 200, "", "", nil)["consumption"].(map[string]any)
	if w := consumption["vehicles"].([]any)[0].(map[string]any)["waiting"].(map[string]any); w["fuelings"] != float64(1) || w["reason"] != "READING_MISSING" {
		t.Fatal("consumption of an own-tank fueling", w)
	}

	// 3. Maintenance plan + work order lifecycle + availability hold
	planRes := matrixCall(t, fx, router, owner, base+"/maintenance/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "SAVE",
		"asset_id": assetID, "name": "Troca Oleo 10k",
		"distance_interval_m": 10000000, "distance_lead_m": 1000000,
		"baseline_day": "2026-11-01", "baseline_odometer_m": 10000000, "eval_day": "2026-11-18",
		"current_odometer_m": 19500000, "rebase_rule": "ACTUAL", "blocking": true,
	}, 200, "", "", nil)["result"].(map[string]any)
	if planRes["state"] != "DUE" {
		t.Fatal("expected preventive plan occurrence DUE", planRes)
	}

	// Disable licence expiry control -> CONTROL_DISABLED
	matrixCall(t, fx, router, owner, base+"/maintenance/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLIANCE_TOGGLE_LICENCE", "licence_enabled": false,
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, base+"/maintenance/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLIANCE_UPSERT",
		"subject_kind": "EMPLOYEE", "subject_id": driver.employee, "item_kind": "CNH", "expiry_day": "2026-12-01", "lead_days": 30,
	}, 409, "CONTROL_DISABLED", "", nil)

	// Work order: owner requests, self-approval blocked, finance approves, start opens hold, overrun checked on close, release hold clears availability
	woID := matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE",
		"asset_id": assetID, "kind": "CORRECTIVE", "description": "Troca pastilha de freio", "invoice_required": true,
	}, 200, "", "", nil)["result"].(map[string]any)["work_order_id"].(string)

	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "QUOTE", "work_order_id": woID, "revision": 1,
		"selected_quote_cents": 50000, "quote_valid_until": time.Now().UTC().Add(48 * time.Hour).Format("2006-01-02"), "tolerance_percent": 10,
	}, 200, "", "", nil)

	// Self-approval denied
	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/review/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "work_order_id": woID,
		"decision": "APPROVE", "approved_cents": 50000, "reason": "self test",
	}, 409, "SELF_APPROVAL", "", nil)

	// Finance approves (SoD honored)
	matrixCall(t, fx, router, finance, base+"/maintenance/work-orders/review/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "work_order_id": woID,
		"decision": "APPROVE", "approved_cents": 50000, "reason": "orcamento validado",
	}, 200, "", "", nil)

	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "SCHEDULE", "work_order_id": woID, "revision": 3,
	}, 200, "", "", nil)

	// START opens maintenance hold on asset
	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "START", "work_order_id": woID, "revision": 4,
	}, 200, "", "", nil)

	avail := matrixCall(t, fx, router, owner, base+"/fleet/assets/"+assetID+"/availability/read", map[string]any{}, 200, "", "", nil)
	if avail["availability"] != "IN_MAINTENANCE" || len(avail["missing_sources"].([]any)) != 0 {
		t.Fatal("expected IN_MAINTENANCE with live maintenance hold source", avail)
	}

	// Upload real document for invoice
	docID, _ := auditorStoredDocument(t, fx, router, owner)

	// COMPLETE within tolerance -> RELEASE_HOLD -> CLOSE
	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLETE", "work_order_id": woID, "revision": 5,
		"lines":      []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 50000}},
		"paid_cents": 50000, "invoice_document_id": docID,
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "RELEASE_HOLD", "work_order_id": woID, "revision": 6,
	}, 200, "", "", nil)
	closed := matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CLOSE", "work_order_id": woID, "revision": 7,
	}, 200, "", "", nil)["result"].(map[string]any)
	if closed["state"] != "CLOSED" {
		t.Fatal("work order did not close cleanly", closed)
	}

	availAfter := matrixCall(t, fx, router, owner, base+"/fleet/assets/"+assetID+"/availability/read", map[string]any{}, 200, "", "", nil)
	if availAfter["availability"] != "AVAILABLE" {
		t.Fatal("hold release did not restore availability", availAfter)
	}

	// 4. KPI Overview & Findings Detection + Self-resolve guard + Settings + Audit
	kpi := matrixCall(t, fx, router, owner, base+"/intelligence/kpis/overview", map[string]any{"dimension": "ORG"}, 200, "", "", nil)["overview"].(map[string]any)
	vals := kpi["values"].([]any)
	if len(vals) != 20 {
		t.Fatalf("expected 20 indicators IND-001..020, got %d", len(vals))
	}

	// Raise finding authored by owner -> owner self-resolve blocked -> finance confirms
	raised := matrixCall(t, fx, router, owner, base+"/intelligence/findings/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "RAISE_OR_DETECT",
		"synthetic_signal_kind": "FT-001", "subject_key": "fuel:f6-test", "asset_id": assetID, "author_membership_id": owner.member,
	}, 200, "", "", nil)["result"].(map[string]any)
	findID := raised["finding_id"].(string)

	matrixCall(t, fx, router, owner, base+"/intelligence/findings/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CONFIRM", "finding_id": findID, "revision": 1, "reason": "self attempt",
	}, 409, "SELF_APPROVAL", "", nil)

	matrixCall(t, fx, router, finance, base+"/intelligence/findings/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CONFIRM", "finding_id": findID, "revision": 1, "reason": "revisado por financeiro",
	}, 200, "", "", nil)

	// Audit list contains our actions
	aud := matrixCall(t, fx, router, owner, base+"/audit/events/list", map[string]any{"limit": 50}, 200, "", "", nil)["events"].([]any)
	if len(aud) == 0 {
		t.Fatal("expected audit events recorded")
	}

	// 5. Governance controls: Legal Hold blocks DELETION_REPLAY -> release -> replay succeeds
	matrixCall(t, fx, router, owner, base+"/consolidation/grants/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "LEGAL_HOLD", "category": "TRIPS", "target_id": assetID, "hold_active": true, "reason": "litigio",
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, base+"/consolidation/grants/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "DELETION_REPLAY", "category": "TRIPS", "target_id": assetID, "reason": "purge attempt",
	}, 409, "HOLD_OPEN", "", nil)
	matrixCall(t, fx, router, owner, base+"/consolidation/grants/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "LEGAL_HOLD", "category": "TRIPS", "target_id": assetID, "hold_active": false, "reason": "litigio encerrado",
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, base+"/consolidation/grants/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "DELETION_REPLAY", "category": "TRIPS", "target_id": assetID, "reason": "purge after release",
	}, 200, "", "", nil)

	// 6. Real F6 Exports via worker dispatcher & MinIO: accounting CSV, PDF, full ZIP
	for _, kind := range []string{"fin.accounting_competence.csv", "rpt.period_summary.pdf", "org.full_export.zip"} {
		req := matrixCall(t, fx, router, owner, base+"/reports/exports/request", map[string]any{
			"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{},
		}, 202, "", "", nil)
		expID := req["export"].(map[string]any)["export_id"].(string)
		if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatalf("dispatch %s failed: found=%v err=%v", kind, found, err)
		}
		capRes := matrixCall(t, fx, router, owner, base+"/reports/exports/"+expID+"/access", map[string]any{}, 200, "", "", nil)
		capTok := capRes["capability"].(string)
		content := matrixCall(t, fx, router, owner, base+"/reports/exports/"+expID+"/content", map[string]any{"capability": capTok}, 200, "", "", nil)
		// BR-RPT-013. Sensitive events extend the original audit row.
		// Neither a capability nor its internal access reference is public.
		traces := matrixCall(t, fx, router, owner, base+"/audit/events/list", map[string]any{"category": "SENSITIVE_ACCESS", "target_id": expID}, 200, "", "", nil)["events"].([]any)
		if len(traces) != 2 {
			t.Fatal("expected one issuance and one delivery", len(traces))
		}
		for _, trace := range traces {
			row := trace.(map[string]any)
			if row["category"] != "SENSITIVE_ACCESS" || row["target_id"] != expID || row["access_id"] != nil || row["capability"] != nil {
				t.Fatal("sensitive audit event scope or fields")
			}
		}
		rawBytes, err := base64.StdEncoding.DecodeString(content["content_base64"].(string))
		if err != nil || len(rawBytes) == 0 {
			t.Fatalf("empty export bytes for %s: %v", kind, err)
		}
		switch kind {
		case "fin.accounting_competence.csv":
			if !strings.Contains(string(rawBytes), "INTERNAL_STOCK_DISPENSE") || !strings.Contains(string(rawBytes), "WORK_ORDER") {
				t.Fatal("accounting competence CSV missing dispense or work order", string(rawBytes))
			}
		case "rpt.period_summary.pdf":
			if !bytes.HasPrefix(rawBytes, []byte("%PDF-1.4")) {
				t.Fatal("period summary export is not valid PDF 1.4")
			}
		case "org.full_export.zip":
			zr, err := zip.NewReader(bytes.NewReader(rawBytes), int64(len(rawBytes)))
			if err != nil {
				t.Fatal("invalid full export zip", err)
			}
			seen := map[string]bool{}
			for _, f := range zr.File {
				seen[f.Name] = true
			}
			if !seen["manifest.json"] || !seen["tanks.csv"] || !seen["work_orders.csv"] || !seen["findings.csv"] {
				t.Fatal("full export zip missing expected entries", seen)
			}
		}
	}

	// Keep unused variable check happy for httptest/json/account
	var _ = http.MethodPost
	var _ = httptest.NewRecorder
	var _ = json.Marshal
	var _ = account.Service{}
	var _ = accountdomain.SHA256Hasher{}
}

// governs sends one governance command as the owner of the company.
func (x payableState) governs(t *testing.T, action string, fields map[string]any, status int, code string) map[string]any {
	t.Helper()
	body := advanceCommand(t, 0, fields)
	body["action"] = action
	result, _ := x.ask(t, x.owner, "/consolidation/grants/save", body, status, code)["result"].(map[string]any)
	return result
}

// otherCompany is a second active company with an owner of its own.
func (x payableState) otherCompany(t *testing.T) payableState {
	t.Helper()
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := foreign.onboarding.Repository.ActivateOrganization(t.Context(), foreign.scope, foreign.actor, foreign.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	out := x
	out.legalFixtureState = foreign
	out.org = foreign.scope.OrgID().String()
	out.base = "/v1/orgs/" + out.org
	out.owner = matrixNewPerson(t, out.deviceFixtureState, x.router)
	matrixAssign(t, out.deviceFixtureState, out.owner, "OWNER", "ORG", "ACTIVE")
	return out
}

// B-BR-EMP-584, 587: a recurring cost enters the open month of its own day in
// the company's time zone, and every record a command names belongs to the
// company.
func TestGovernanceCostsRespectLockAndOwnRecords(t *testing.T) {
	x := payableHTTP(t)
	fueling, expense := x.fuel(t, "81240", "184200000", "PIX")
	payable := x.owe(t, x.supplier(t, "Oficina Central"), "81240", expense)
	now := x.declaredNow(t).UTC()
	day := time.Date(now.Year(), now.Month(), 15, 12, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	month, following := day.Format("2006-01"), day.AddDate(0, 1, 0).Format("2006-01")
	zone, err := time.LoadLocation(x.value(t, `SELECT time_zone FROM organizations WHERE org_id=$1`))
	if err != nil {
		t.Fatal(err)
	}
	// The last half hour of a month in the company is already the next one in UTC.
	evening := func(months int) time.Time {
		at := time.Date(day.Year(), day.Month()+time.Month(months+1), 1, 0, 0, 0, 0, zone).Add(-30 * time.Minute)
		if at.UTC().Month() == at.Month() {
			t.Fatal("the company is not west of UTC", zone)
		}
		return at
	}
	fine := func(asset string, at time.Time, period string) map[string]any {
		return map[string]any{"asset_id": asset, "kind": "FINE", "recurrence_key": onboardingID(t), "period_month": period, "amount_centavos": 19523, "occurred_at": at.Format(time.RFC3339)}
	}
	statement := func(reason string, payables ...string) map[string]any {
		return map[string]any{"kind": "SUPPLIER_INVOICE", "reference_code": "Synthetic 4512", "period_month": month, "amount_centavos": 81240, "payable_ids": payables, "reason": reason}
	}
	price := func(fueling string) map[string]any {
		return map[string]any{"fueling_id": fueling, "station_id": "synthetic-station", "product": "DIESEL_S10", "unit": "L", "unit_price_milli": 6490, "price_condition": "CASH"}
	}
	stored := func() string {
		return x.value(t, `SELECT concat_ws(' ',(SELECT count(*) FROM org_recurring_and_fine_costs WHERE org_id=$1),(SELECT count(*) FROM org_operating_cost_entries WHERE org_id=$1),
 (SELECT count(*) FROM org_payable_statements WHERE org_id=$1),(SELECT count(*) FROM org_voluntary_price_publications WHERE org_id=$1),(SELECT count(*) FROM org_f6_commands WHERE org_id=$1))`)
	}

	kept := fine(x.vehicle.AssetID, day, month)
	x.governs(t, "RECURRING_COST", kept, 200, "")
	if got := x.governs(t, "PAYABLE_STATEMENT", statement("", payable), 200, ""); got["state"] != "OPEN" || got["settled_centavos"] != float64(0) {
		t.Fatal("statement", got)
	}
	x.governs(t, "VOLUNTARY_PRICE", price(fueling), 200, "")
	x.ask(t, x.owner, "/finance/periods/"+month+"/close", advanceCommand(t, 1, nil), 200, "")
	before := stored()
	if before != "1 1 1 1 3" {
		t.Fatal("stored", before)
	}

	other := x.otherCompany(t)
	for name, c := range map[string]struct {
		company payableState
		action  string
		fields  map[string]any
		status  int
		code    string
	}{
		"cost in a locked month":             {x, "RECURRING_COST", fine(x.vehicle.AssetID, day, month), 409, "PERIOD_LOCKED"},
		"cost of a locked day, other month":  {x, "RECURRING_COST", fine(x.vehicle.AssetID, day, following), 422, "VALIDATION_FAILED"},
		"cost of another day, locked month":  {x, "RECURRING_COST", fine(x.vehicle.AssetID, day.AddDate(0, 1, 0), month), 422, "VALIDATION_FAILED"},
		"cost of a locked month's evening":   {x, "RECURRING_COST", fine(x.vehicle.AssetID, evening(0), month), 409, "PERIOD_LOCKED"},
		"cost of that evening, other month":  {x, "RECURRING_COST", fine(x.vehicle.AssetID, evening(0).UTC(), following), 422, "VALIDATION_FAILED"},
		"cost of an unknown asset":           {x, "RECURRING_COST", fine(onboardingID(t), day.AddDate(0, 1, 0), following), 404, "NOT_FOUND"},
		"cost of another company's asset":    {other, "RECURRING_COST", fine(x.vehicle.AssetID, day.AddDate(0, 1, 0), following), 404, "NOT_FOUND"},
		"statement sent as paid":             {x, "PAYABLE_STATEMENT", statement("SETTLE", payable), 422, "VALIDATION_FAILED"},
		"statement of an unknown payable":    {x, "PAYABLE_STATEMENT", statement("", payable, onboardingID(t)), 404, "NOT_FOUND"},
		"statement of another company's one": {other, "PAYABLE_STATEMENT", statement("", payable), 404, "NOT_FOUND"},
		"statement of no identifier":         {x, "PAYABLE_STATEMENT", statement("", "4512"), 422, "VALIDATION_FAILED"},
		"price of an unknown fueling":        {x, "VOLUNTARY_PRICE", price(onboardingID(t)), 404, "NOT_FOUND"},
		"price of another company's fueling": {other, "VOLUNTARY_PRICE", price(fueling), 404, "NOT_FOUND"},
	} {
		t.Run(name, func(t *testing.T) { c.company.governs(t, c.action, c.fields, c.status, c.code) })
	}
	if after := stored(); after != before {
		t.Fatal("a refused command left a record", before, after)
	}
	x.governs(t, "RECURRING_COST", fine(x.vehicle.AssetID, day.AddDate(0, 1, 0), following), 200, "")
	late := x.governs(t, "RECURRING_COST", fine(x.vehicle.AssetID, evening(1).UTC(), following), 200, "")
	if got := x.value(t, `SELECT reporting_day::text FROM org_operating_cost_entries WHERE org_id=$1 AND id=$2`, late["expense_id"]); got != evening(1).Format("2006-01-02") {
		t.Fatal("reporting day", got)
	}
}

// B-BR-EMP-588, 650: the release of a hold states its reason and never ends a
// hold of the platform; the switch of the licence control has one door.
func TestGovernanceHoldReleaseAndReservedPolicy(t *testing.T) {
	x := payableHTTP(t)
	hold := func(category, reason string, active bool) map[string]any {
		return map[string]any{"category": category, "target_id": x.vehicle.AssetID, "hold_active": active, "reason": reason}
	}
	purge := func(category string) map[string]any {
		return map[string]any{"category": category, "target_id": x.vehicle.AssetID, "reason": "Synthetic purge"}
	}
	place := func(t *testing.T, category string, actor any) {
		t.Helper()
		if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,target_id,hold_active,responsible_context,state,reason,actor_membership_id)
 VALUES($1,$2,$3,'LEGAL_HOLD',$4,$5,true,'PLATFORM','HELD','Synthetic order',$6)`, x.org, onboardingID(t), onboardingID(t), category, x.vehicle.AssetID, actor); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("release states its reason", func(t *testing.T) {
		x.governs(t, "LEGAL_HOLD", hold("TRIPS", "Synthetic order", true), 200, "")
		for _, reason := range []string{"", "  "} {
			x.governs(t, "LEGAL_HOLD", hold("TRIPS", reason, false), 422, "VALIDATION_FAILED")
		}
		x.governs(t, "DELETION_REPLAY", purge("TRIPS"), 409, "HOLD_OPEN")
		x.governs(t, "LEGAL_HOLD", hold("TRIPS", "Synthetic order ended", false), 200, "")
		x.governs(t, "DELETION_REPLAY", purge("TRIPS"), 200, "")
	})
	t.Run("company names no platform hold", func(t *testing.T) {
		labelled := hold("DOCUMENTS", "Synthetic order", true)
		labelled["responsible_context"] = "PLATFORM"
		x.governs(t, "LEGAL_HOLD", labelled, 422, "VALIDATION_FAILED")
	})
	t.Run("platform hold stays", func(t *testing.T) {
		place(t, "TRACKING", nil)
		x.governs(t, "LEGAL_HOLD", hold("TRACKING", "Synthetic order ended", false), 409, "HOLD_OPEN")
		x.governs(t, "DELETION_REPLAY", purge("TRACKING"), 409, "HOLD_OPEN")
	})
	t.Run("company hold stored under the platform label", func(t *testing.T) {
		place(t, "FUELINGS", x.owner.member)
		x.governs(t, "LEGAL_HOLD", hold("FUELINGS", "Synthetic order ended", false), 200, "")
		x.governs(t, "DELETION_REPLAY", purge("FUELINGS"), 200, "")
	})
	t.Run("licence control has one door", func(t *testing.T) {
		x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 0, map[string]any{"action": "COMPLIANCE_TOGGLE_LICENCE", "licence_enabled": true}), 200, "")
		x.governs(t, "RETENTION_POLICY", map[string]any{"category": "DRIVER_LICENCE_CONTROL", "retention_days": 30}, 422, "VALIDATION_FAILED")
		if on := x.value(t, `SELECT org_driver_licence_control($1::uuid)::text`); on != "true" {
			t.Fatal("licence control", on)
		}
		x.governs(t, "RETENTION_POLICY", map[string]any{"category": "TRIPS", "retention_days": 30}, 200, "")
	})
}

// B-BR-EMP-589: a consolidation grant needs the consent of the other company.
// Until that company can give it nobody opens a grant, and the answers are
// alike for every counterpart and every grant that is not the company's own.
func TestConsolidationGrantStaysClosedWithoutSecondConsent(t *testing.T) {
	x := payableHTTP(t)
	other := x.otherCompany(t)
	const code = "synthetic-proposal-code"
	digest := sha256.Sum256([]byte(code))
	store := func(state string) string {
		t.Helper()
		id := onboardingID(t)
		// The server role has no right to store one.
		if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.org); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `INSERT INTO org_consolidation_grants(org_id,id,operation_id,counterpart_org_id,allowed_datasets_json,proposal_code_hash,state,proposed_by_org_id,valid_until)
 VALUES($1,$2,$3,$4,'["kpi"]',$5,$6,$1,clock_timestamp()+interval '7 days')`, x.org, id, onboardingID(t), other.org, hex.EncodeToString(digest[:]), state)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	states := func() string {
		return x.value(t, `SELECT COALESCE(string_agg(state||'/'||revision,' ' ORDER BY state),'') FROM org_consolidation_grants WHERE org_id=$1`)
	}
	grant := func(id string) map[string]any {
		return map[string]any{"grant_id": id, "revision": 1, "proposal_code": code}
	}
	proposed, active := store("PROPOSED"), store("ACTIVE")

	for name, counterpart := range map[string]string{"an existing company": other.org, "an unknown company": onboardingID(t), "the company itself": x.org} {
		t.Run("propose to "+name, func(t *testing.T) {
			x.governs(t, "PROPOSE", map[string]any{"counterpart_org_id": counterpart, "allowed_datasets": []string{"kpi"}, "proposal_code": code}, 409, "CONTROL_DISABLED")
		})
	}
	for name, c := range map[string]struct {
		company payableState
		id      string
	}{"the proposer": {x, proposed}, "the counterpart": {other, proposed}, "an unknown grant": {x, onboardingID(t)}} {
		t.Run("accept by "+name, func(t *testing.T) { c.company.governs(t, "ACCEPT", grant(c.id), 409, "CONTROL_DISABLED") })
	}
	for _, action := range []string{"DECLINE", "END"} {
		for name, c := range map[string]struct {
			company payableState
			id      string
		}{"another company's grant": {other, proposed}, "an unknown grant": {other, onboardingID(t)}} {
			t.Run(strings.ToLower(action)+" "+name, func(t *testing.T) { c.company.governs(t, action, grant(c.id), 404, "NOT_FOUND") })
		}
	}
	if got := states(); got != "ACTIVE/1 PROPOSED/1" {
		t.Fatal("a refused command changed the grants", got)
	}
	// What an earlier release stored can still be ended by its company.
	x.governs(t, "DECLINE", grant(proposed), 200, "")
	x.governs(t, "END", grant(active), 200, "")
	if got := states(); got != "DECLINED/2 ENDED/2" {
		t.Fatal("stored grants", got)
	}
}
