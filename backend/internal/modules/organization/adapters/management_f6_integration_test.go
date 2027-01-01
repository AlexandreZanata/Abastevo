//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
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
		org_maintenance_plans, org_maintenance_occurrences, org_work_orders, org_work_order_past_holds, org_work_order_quotes,
		org_compliance_items, org_fleet_components, org_parts_stock_items, org_insurance_policies,
		org_kpi_snapshots, org_price_comparisons, org_finding_settings, org_finding_runs, org_findings,
		org_report_schedules, org_recurring_and_fine_costs, org_payable_statements,
		org_retention_and_holds, org_consolidation_grants, org_custom_roles, org_voluntary_price_publications
	TO ` + role + `; GRANT USAGE ON SEQUENCE org_work_orders_number_seq TO ` + role + `;
	GRANT EXECUTE ON FUNCTION org_fueling_import_service(uuid,uuid,text,timestamptz,timestamptz) TO ` + role + `;
	GRANT SELECT ON org_approval_policies, org_settings_heads, org_settings_versions, org_delegations TO ` + role + `;
	GRANT SELECT, INSERT ON org_approval_steps TO ` + role + `;
	GRANT EXECUTE ON FUNCTION org_approval_levels(uuid,bigint),org_approval_giver(uuid,uuid),org_approval_people(uuid,text,uuid,bigint),org_approval_standing(uuid,text,uuid,bigint,bigint,uuid) TO ` + role + `;
	GRANT SELECT ON org_imported_fuelings, org_fueling_imports, org_fueling_import_lines, org_fueling_import_reversals, org_expenses, org_expense_splits, org_expense_split_parts, org_expense_review_entries, org_fueling_review_entries, org_trip_review_entries, org_meter_reading_states, org_meter_segments, org_asset_tanks, org_fueling_warnings, org_fuelings, org_trips, org_documents, org_sync_review_items, org_sync_review_resolutions, org_meters, org_meter_readings, org_finance_periods, org_asset_unit_periods, org_asset_cost_centre_periods, org_assets, org_asset_revisions, org_asset_lifecycle_events, org_asset_blocks, org_employee_profiles, org_units, org_cost_centres TO ` + role
	if _, err := f.Admin.Exec(t.Context(), stmt); err != nil {
		t.Fatal("grant f6 tables:", err)
	}
}

func verifyReportPublication(t *testing.T, router http.Handler, serial string, raw []byte) {
	t.Helper()
	lookup := func(body string, want int, status string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/reports/verify", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != want || out.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response", out.Code)
		}
		if status != "" {
			var result map[string]any
			if json.Unmarshal(out.Body.Bytes(), &result) != nil || result["status"] != status || result["serial"] != serial || result["page"] != 1.0 || result["pages"] == nil || result["issued_at"] == nil {
				t.Fatal("incomplete receipt")
			}
			// Only the holder of the whole file gets the two page digests.
			fields := 5
			if status == "VERIFIED" {
				fields = 7
			}
			if len(result) != fields || (result["text_sha256"] != nil) != (status == "VERIFIED") || (result["image_sha256"] != nil) != (status == "VERIFIED") {
				t.Fatal("private or incomplete receipt", status)
			}
		}
	}
	check := func(content []byte, want string) {
		t.Helper()
		lookup(fmt.Sprintf(`{"serial":"%s","page":1,"sha256":"%x"}`, serial, sha256.Sum256(content)), 200, want)
	}
	lookup(fmt.Sprintf(`{"serial":"%s"}`, serial), 200, "REGISTERED")
	check(raw, "VERIFIED")
	check(append(bytes.Clone(raw), 0), "MISMATCH")
	for _, marker := range []string{"\n%ABASTEVO-TEXT ", "\n%ABASTEVO-IMAGE "} {
		tampered := bytes.Clone(raw)
		_, after, ok := bytes.Cut(tampered, []byte(marker))
		if !ok {
			t.Fatal("missing page layer")
		}
		_, part, ok := bytes.Cut(after, []byte("\nstream\n"))
		if !ok {
			t.Fatal("missing stream")
		}
		part[0] ^= 1
		check(tampered, "MISMATCH")
	}
	lookup(fmt.Sprintf(`{"serial":"%s","page":32}`, serial), 404, "")
	lookup(`{"serial":"ca4fb02a08e04a0d944d0526d8f70002"}`, 404, "")
}

func TestManagementF6EndToEndFlow(t *testing.T) {
	// A package spans multiple modules. Use the same reviewed login as
	// the real export worker, with no supplemental permissions.
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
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
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_settings_commands,org_role_commands TO "+role+"; GRANT SELECT,INSERT,UPDATE ON org_ownership_transfers,identity_rate_windows TO "+role+
		"; GRANT SELECT,INSERT ON org_notification_recipients,org_notification_deliveries TO "+role+
		"; GRANT SELECT,INSERT,UPDATE ON org_notification_requests,org_notification_notices,org_notification_preferences,org_notification_budgets TO "+role+
		"; GRANT USAGE ON SEQUENCE org_notification_notices_position_seq TO "+role); err != nil {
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

	beforeDispense := databaseInstant(t, fx.legalFixtureState)
	// Dispense 40L -> 40% of 60000 = 24000 centavos recognized once
	disp := matrixCall(t, fx, router, owner, base+"/stock/movements/record", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"tank_id": tankA, "kind": "DISPENSE", "product": "DIESEL_S10", "asset_id": assetID,
		"quantity_milli": 40000, "fill": "FULL", "occurred_at": time.Now().UTC().Add(-30 * time.Minute).Format(time.RFC3339),
	}, 200, "", "", nil)["result"].(map[string]any)["movement"].(map[string]any)
	if disp["recognized_expense_centavos"] != float64(24000) || disp["pool_quantity_after_milli"] != float64(60000) || disp["pool_value_after_centavos"] != float64(36000) {
		t.Fatal("stock moving average valuation mismatch", disp)
	}
	// Backdating the physical pump event cannot change an earlier index.
	for _, sample := range []struct {
		when    time.Time
		present bool
	}{{beforeDispense, false}, {databaseInstant(t, fx.legalFixtureState), true}} {
		file, err := reportContent(t, fx.legalFixtureState, "rpt.fueling_statement.pdf", sample.when, exports.DefaultLimits(), []byte(`{"period_start":"2000-01-01","period_end":"2099-12-31"}`))
		if err != nil || bytes.Contains(file.Bytes, []byte("volume=1 first=1 last=1 sha256=")) != sample.present {
			t.Fatal("backdated dispense changed index cutoff", sample.present, err)
		}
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
		"baseline_day": "2026-11-01", "baseline_odometer_m": 500000, "eval_day": "2026-11-18",
		"current_odometer_m": 500000, "rebase_rule": "ACTUAL", "blocking": true,
	}, 200, "", "", nil)["result"].(map[string]any)
	if planRes["state"] != "DUE" {
		t.Fatal("the reading of the meter did not make the service DUE", planRes)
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
		"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLETE", "work_order_id": woID, "revision": 5, "missing_reading_reason": "Synthetic display off",
		"lines":      []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 50000}},
		"paid_cents": 50000, "invoice_document_id": docID,
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, base+"/maintenance/work-orders/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "RELEASE_HOLD", "work_order_id": woID, "revision": 6, "missing_reading_reason": "Synthetic display off",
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
	findID := onboardingID(t)
	plantRow(t, fx.f, `INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,author_membership_id,severity,state,title,non_proof_note) VALUES($1,$2,'FT-001','fuel:f6-test',$3,$4,'MEDIUM','OPEN','Synthetic','Synthetic')`,
		fx.scope.OrgID().String(), findID, assetID, owner.member)

	matrixCall(t, fx, router, owner, base+"/intelligence/findings/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CONFIRM", "finding_id": findID, "revision": 1, "reason": "self attempt", "followup_action": "NONE",
	}, 409, "SELF_APPROVAL", "", nil)

	matrixCall(t, fx, router, finance, base+"/intelligence/findings/decide", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "CONFIRM", "finding_id": findID, "revision": 1, "reason": "revisado por financeiro", "followup_action": "NONE",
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
	for _, kind := range []string{"fin.accounting_competence.csv", "rpt.period_summary.pdf", "rpt.trip_logbook.pdf", "rpt.fueling_statement.pdf", "org.full_export.zip"} {
		req := matrixCall(t, fx, router, owner, base+"/reports/exports/request", map[string]any{
			"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{},
		}, 202, "", "", nil)
		if _, ok := req["export"].(map[string]any)["report_serial"]; ok {
			t.Fatal("queued export exposed an issuance")
		}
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
		view := matrixCall(t, fx, router, owner, base+"/reports/exports/"+expID+"/read", map[string]any{}, 200, "", "", nil)
		if _, ok := view["report_serial"]; ok != strings.HasSuffix(kind, ".pdf") {
			t.Fatal("unexpected issuance state", kind)
		}
		switch kind {
		case "fin.accounting_competence.csv":
			if !strings.Contains(string(rawBytes), "INTERNAL_STOCK_DISPENSE") || !strings.Contains(string(rawBytes), "WORK_ORDER") {
				t.Fatal("accounting competence CSV missing dispense or work order", string(rawBytes))
			}
		case "rpt.period_summary.pdf", "rpt.trip_logbook.pdf", "rpt.fueling_statement.pdf":
			serial, ok := view["report_serial"].(string)
			if !ok || len(serial) != 32 || !bytes.Contains(rawBytes, []byte(serial)) {
				t.Fatal("missing serial in requester view")
			}
			verifyReportPublication(t, router, serial, rawBytes)
			if !bytes.HasPrefix(rawBytes, []byte("%PDF-1.4")) {
				t.Fatal("report export is not valid PDF 1.4", kind)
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

// B-BR-EMP-590: a custom role takes any permission of the catalog, and nothing
// else, but for the two that nobody delegates.
func TestCustomRoleTakesOnlyPermissionsOfTheCatalog(t *testing.T) {
	x := payableHTTP(t)
	reserved := []string{"org.group.manage", "org.lifecycle.manage"}
	var allowed []string
	for _, known := range permissions.SystemCatalog().Permissions() {
		if !slices.Contains(reserved, string(known)) {
			allowed = append(allowed, string(known))
		}
	}
	if len(allowed) != len(permissions.SystemCatalog().Permissions())-len(reserved) {
		t.Fatal("a reserved permission left the catalog")
	}
	role := func(list []string, status int, code string) {
		t.Helper()
		x.governs(t, "CUSTOM_ROLE", map[string]any{"role_key": "night_desk", "role_name": "Night desk", "permissions": list}, status, code)
	}
	stored := func() string {
		t.Helper()
		return x.value(t, `SELECT COALESCE(string_agg(key||' '||revision||' '||permissions_json::text,','),'') FROM org_custom_roles WHERE org_id=$1`)
	}
	refused := [][]string{{}, {""}, {"org.unknown.run"}, {"ORG.SETTINGS.MANAGE"}, {" " + allowed[0]}, {allowed[0] + ".all"}, {"*"},
		{allowed[0], "org.unknown.run"}}
	for _, name := range reserved {
		refused = append(refused, []string{name}, []string{allowed[0], name}, append(slices.Clone(allowed), name))
	}
	for _, list := range refused {
		role(list, 422, "VALIDATION_FAILED")
	}
	if got := stored(); got != "" {
		t.Fatal("a refused role was stored", got)
	}
	role(allowed, 200, "")
	created := stored()
	if !strings.HasPrefix(created, "night_desk 1 ") {
		t.Fatal("every permission of the catalog", created)
	}
	for _, name := range allowed {
		if !strings.Contains(created, `"`+name+`"`) {
			t.Error("missing", name)
		}
	}
	// A change of the role passes the same check.
	for _, list := range refused {
		role(list, 422, "VALIDATION_FAILED")
	}
	if got := stored(); got != created {
		t.Fatal("a refused change was stored", got)
	}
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

// records plants one row of each kind that a maintenance command can name.
func (x payableState) records(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{"employee": x.owner.employee}
	if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		for name, statement := range map[string]string{
			"asset": `INSERT INTO org_assets SELECT(jsonb_populate_record(a,jsonb_build_object('org_id',$1::uuid,'id',$2::uuid))).* FROM org_assets a WHERE a.id=$3`,
			"document": `INSERT INTO org_documents(org_id,id,kind,data_mode,operation_id,created_by,original_sha256,original_bytes,original_type,storage_state,storage_revision,extraction_state,extraction_revision,
 structure_state,structure_revision,conference_state,conference_revision,reconciliation_state,fiscal_state,fiscal_revision)
VALUES($1,$2,'RECEIPT','SYNTHETIC',$2,$3,repeat('ab',32),1024,'image/jpeg','UPLOADING',1,'NONE',1,'NOT_APPLICABLE',1,'UNCONFERRED',1,'UNALLOCATED','NOT_CONSULTED',1)`,
			"report": `INSERT INTO org_incident_reports(org_id,id,operation_id,payload_digest,report_type,asset_id,description,blocks_use,reporter_account_id,reporter_membership_id,
 reporter_employee_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,state,revision)
VALUES($1,$2,$2,'sha256:'||repeat('0',64),'DAMAGE',$3,'Synthetic damage',false,$2,$2,$2,$2,clock_timestamp(),0,'America/Cuiaba',-14400,'REPORTED',1)`,
			"run": `INSERT INTO org_checklist_runs(org_id,id,operation_id,payload_digest,asset_id,context,template_id,template_version,policy_revision,server_policy_revision,
 started_at,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,device_outcome,recheck_outcome,outcome,outcome_differs,template_superseded,acknowledged,
 author_account_id,author_membership_id,author_employee_id,enrollment_id,revision)
VALUES($1,$2,$2,'sha256:'||repeat('0',64),$3,'DEPARTURE',$2,1,1,1,date_trunc('microseconds',clock_timestamp()),clock_timestamp(),0,'America/Cuiaba',-14400,
 'BLOCKING','BLOCKING','BLOCKING',false,false,false,$2,$2,$2,$2,1)`,
			"occurrence": `INSERT INTO org_maintenance_occurrences(org_id,id,plan_id,asset_id,sequence,state) VALUES($1,$2,$2,$3,1,'DUE')`,
			"order":      `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id) VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic order','REQUESTED',$3)`,
			"policy":     `INSERT INTO org_insurance_policies(org_id,id,operation_id,policy_number,insurer_name,valid_from,expiry_day,state) SELECT $1,$2,$2,'Synthetic 1','Synthetic insurer','2026-01-01','2027-01-01','ACTIVE' WHERE $3::uuid IS NOT NULL`,
			"component":  `INSERT INTO org_fleet_components(org_id,id,operation_id,asset_id,kind,serial_number,state) VALUES($1,$2,$2,$3,'TYRE','SYN-0','INSTALLED')`,
		} {
			out[name] = onboardingID(t)
			if _, err := tx.Exec(t.Context(), statement, x.org, out[name], x.vehicle.AssetID); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal("records fixture", err)
	}
	return out
}

// B-BR-EMP-572, 573, 575: a record that a maintenance or stock command names
// is a record of the company, and a command that changes nothing is refused.
func TestMaintenanceRefusesUnknownReferences(t *testing.T) {
	x := payableHTTP(t)
	own, foreign := x.records(t), x.otherCompany(t).records(t)
	const plans, orders, movements = "/maintenance/plans/save", "/maintenance/work-orders/save", "/stock/movements/record"
	tank := x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": "Synthetic tank", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000}), 200, "")["tank"].(map[string]any)["id"].(string)
	stored := func() string {
		return x.value(t, `SELECT concat_ws(' ',(SELECT count(*) FROM org_compliance_items WHERE org_id=$1),(SELECT count(*) FROM org_insurance_policies WHERE org_id=$1),
 (SELECT count(*) FROM org_fleet_components WHERE org_id=$1),(SELECT count(*) FROM org_parts_stock_items WHERE org_id=$1),(SELECT count(*) FROM org_work_orders WHERE org_id=$1),
 (SELECT count(*) FROM org_fuel_tank_movements WHERE org_id=$1),(SELECT count(*) FROM org_f6_commands WHERE org_id=$1),
 (SELECT string_agg(claim_state||revision,',' ORDER BY id) FROM org_insurance_policies WHERE org_id=$1),(SELECT string_agg(state||revision,',' ORDER BY id) FROM org_fleet_components WHERE org_id=$1))`)
	}
	x.ask(t, x.owner, plans, advanceCommand(t, 0, map[string]any{"action": "COMPLIANCE_TOGGLE_LICENCE", "licence_enabled": true}), 200, "")
	item := func(kind, subject string, more map[string]any) map[string]any {
		body := map[string]any{"action": "COMPLIANCE_UPSERT", "subject_kind": kind, "subject_id": subject, "item_kind": "SYNTHETIC", "expiry_day": "2026-12-01", "lead_days": 30}
		maps.Copy(body, more)
		return body
	}
	origin := func(kind, id string) map[string]any {
		return map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair", "origin_kind": kind, "origin_id": id}
	}
	claim := func(policy, report string) map[string]any {
		return map[string]any{"action": "INSURANCE_CLAIM", "policy_id": policy, "claim_state": "OPEN", "incident_report_id": report}
	}
	insure := func(assets ...string) map[string]any {
		return map[string]any{"action": "INSURANCE_SAVE", "policy_number": "Synthetic 2", "insurer_name": "Synthetic insurer", "valid_from": "2026-01-01", "expiry_day": "2027-01-01", "asset_ids": assets}
	}
	component := func(asset, order string) map[string]any {
		return map[string]any{"action": "COMPONENT_SAVE", "component_kind": "TYRE", "serial_number": "SYN-" + onboardingID(t), "asset_id": asset, "work_order_id": order}
	}
	removal := func(id string) map[string]any {
		return map[string]any{"action": "COMPONENT_SAVE", "component_id": id, "component_state": "REMOVED"}
	}
	part := func(order string) map[string]any {
		return map[string]any{"action": "PART_MOVEMENT", "part_code": "SYN-1", "part_name": "Synthetic part", "part_unit": "UNIT", "part_delta_milli": 1000, "part_amount_centavos": 100, "work_order_id": order}
	}
	receipt := func(document string) map[string]any {
		return map[string]any{"kind": "RECEIPT", "tank_id": tank, "product": "DIESEL_S10", "quantity_milli": 1000, "amount_centavos": 600, "document_id": document}
	}
	named := []struct {
		name, path, table string
		body              func(id string) map[string]any
	}{
		{"compliance asset", plans, "asset", func(id string) map[string]any { return item("ASSET", id, nil) }},
		{"compliance employee", plans, "employee", func(id string) map[string]any { return item("EMPLOYEE", id, nil) }},
		{"compliance document", plans, "document", func(id string) map[string]any {
			return item("ASSET", x.vehicle.AssetID, map[string]any{"document_id": id})
		}},
		{"insured asset", plans, "asset", func(id string) map[string]any { return insure(x.vehicle.AssetID, id) }},
		{"claim policy", plans, "policy", func(id string) map[string]any { return claim(id, "") }},
		{"claim report", plans, "report", func(id string) map[string]any { return claim(own["policy"], id) }},
		{"component asset", orders, "asset", func(id string) map[string]any { return component(id, "") }},
		{"component work order", orders, "order", func(id string) map[string]any { return component("", id) }},
		{"component removal", orders, "component", removal},
		{"part work order", orders, "order", part},
		{"occurrence origin", orders, "occurrence", func(id string) map[string]any { return origin("PREVENTIVE_OCCURRENCE", id) }},
		{"report origin", orders, "report", func(id string) map[string]any { return origin("INCIDENT_REPORT", id) }},
		{"checklist origin", orders, "run", func(id string) map[string]any { return origin("CHECKLIST_RUN", id) }},
		{"receipt document", movements, "document", receipt},
	}
	refuse := func(t *testing.T, path string, body map[string]any, status int, code string) {
		t.Helper()
		before := stored()
		x.ask(t, x.owner, path, advanceCommand(t, 0, body), status, code)
		if after := stored(); after != before {
			t.Fatal("a refused command left a record", before, after)
		}
	}
	for _, c := range named {
		t.Run(c.name, func(t *testing.T) {
			for who, id := range map[string]string{"unknown": onboardingID(t), "another company": foreign[c.table]} {
				t.Run(who, func(t *testing.T) { refuse(t, c.path, c.body(id), 404, "NOT_FOUND") })
			}
			t.Run("malformed", func(t *testing.T) { refuse(t, c.path, c.body("4512"), 422, "VALIDATION_FAILED") })
			t.Run("own", func(t *testing.T) {
				x.ask(t, x.owner, c.path, advanceCommand(t, 0, c.body(own[c.table])), 200, "")
			})
		})
	}
	for name, c := range map[string]struct {
		path string
		body map[string]any
	}{
		"unreadable evaluation day":       {plans, item("ASSET", x.vehicle.AssetID, map[string]any{"eval_day": "2026-13-40"})},
		"compliance of another kind":      {plans, item("TRAILER", x.vehicle.AssetID, nil)},
		"claim without a policy":          {plans, claim("", "")},
		"origin of a manual work order":   {orders, origin("MANUAL", own["report"])},
		"origin of a request of a driver": {orders, origin("DRIVER_REQUEST", own["report"])},
	} {
		t.Run(name, func(t *testing.T) { refuse(t, c.path, c.body, 422, "VALIDATION_FAILED") })
	}
	t.Run("policy without assets", func(t *testing.T) { x.ask(t, x.owner, plans, advanceCommand(t, 0, insure()), 200, "") })
	t.Run("stale component", func(t *testing.T) {
		x.ask(t, x.owner, orders, advanceCommand(t, 1, removal(own["component"])), 409, "CONFLICT")
		x.ask(t, x.owner, orders, advanceCommand(t, 2, removal(own["component"])), 200, "")
	})
}

// B-BR-EMP-572: whoever records the stock measures, receives and dispenses.
// The balance of a tank is corrected only by who manages the tanks.
func TestStockCorrectionNeedsTankManagement(t *testing.T) {
	x := payableHTTP(t)
	person := func(role string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, p, role, "ORG", "ACTIVE")
		return p
	}
	operations := person("OPERATIONS_STAFF")
	tank := x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": "Synthetic tank", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000}), 200, "")["tank"].(map[string]any)["id"].(string)
	record := func(t *testing.T, who matrixPerson, fields map[string]any, status int, code, permission string) {
		t.Helper()
		body := advanceCommand(t, 0, fields)
		body["tank_id"], body["product"] = tank, "DIESEL_S10"
		matrixCall(t, x.deviceFixtureState, x.router, who, x.base+"/stock/movements/record", body, status, code, permission, nil)
	}
	balance := func() string {
		return x.value(t, `SELECT concat_ws(' ',quantity_milli,value_centavos,revision,(SELECT count(*) FROM org_fuel_tank_movements WHERE org_id=$1),(SELECT count(*) FROM org_fuel_tank_reconciliations WHERE org_id=$1)) FROM org_fuel_tanks WHERE org_id=$1 AND id=$2`, tank)
	}
	measured := func(quantity int, apply bool) map[string]any {
		return map[string]any{"kind": "RECONCILE", "measured_milli": quantity, "apply_adjustment": apply, "reason": "Synthetic measurement"}
	}
	corrected := map[string]any{"kind": "ADJUST", "delta_milli": -1000, "reason": "Synthetic correction"}

	record(t, operations, map[string]any{"kind": "RECEIPT", "quantity_milli": 100000, "amount_centavos": 60000}, 200, "", "")
	record(t, operations, map[string]any{"kind": "DISPENSE", "quantity_milli": 1000, "asset_id": x.vehicle.AssetID, "fill": "FULL"}, 200, "", "")
	record(t, operations, measured(98000, false), 200, "", "")
	before := balance()
	if before != "99000 59400 3 2 1" {
		t.Fatal("recorded stock", before)
	}
	for name, fields := range map[string]map[string]any{"correction": corrected, "measurement that corrects": measured(98000, true), "measurement without a difference": measured(99000, true)} {
		t.Run(name, func(t *testing.T) { record(t, operations, fields, 403, "FORBIDDEN", "stock.tank.manage") })
	}
	if after := balance(); after != before {
		t.Fatal("a refused correction changed the stock", before, after)
	}
	for _, who := range []matrixPerson{x.owner, person("ADMIN"), person("FLEET_MANAGER")} {
		record(t, who, corrected, 200, "", "")
		record(t, who, measured(98000, true), 200, "", "")
	}
	if after := balance(); !strings.HasPrefix(after, "98000 ") {
		t.Fatal("corrected stock", after)
	}
}

// BR-STOCK-002: an absent amount is not free fuel and an absent measurement is
// not an empty tank. A gift and an empty tank are said with an explicit zero.
func TestStockRefusesAnAbsentAmountOrMeasurement(t *testing.T) {
	x := payableHTTP(t)
	tank := x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": "Synthetic tank", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000}), 200, "")["tank"].(map[string]any)["id"].(string)
	record := func(t *testing.T, fields map[string]any, status int, code string) {
		t.Helper()
		body := advanceCommand(t, 0, fields)
		body["tank_id"], body["product"] = tank, "DIESEL_S10"
		x.ask(t, x.owner, "/stock/movements/record", body, status, code)
	}
	stored := func() string {
		return x.value(t, `SELECT concat_ws(' ',quantity_milli,value_centavos,(SELECT count(*) FROM org_fuel_tank_movements WHERE org_id=$1),(SELECT count(*) FROM org_fuel_tank_reconciliations WHERE org_id=$1)) FROM org_fuel_tanks WHERE org_id=$1 AND id=$2`, tank)
	}
	record(t, map[string]any{"kind": "RECEIPT", "quantity_milli": 100000, "amount_centavos": 60000}, 200, "")
	for name, fields := range map[string]map[string]any{
		"purchase without an amount":                {"kind": "RECEIPT", "quantity_milli": 100000},
		"purchase with a null amount":               {"kind": "RECEIPT", "quantity_milli": 100000, "amount_centavos": nil},
		"purchase without a quantity":               {"kind": "RECEIPT", "amount_centavos": 60000},
		"measurement without a value":               {"kind": "RECONCILE", "reason": "Synthetic measurement"},
		"measurement that corrects without a value": {"kind": "RECONCILE", "reason": "Synthetic measurement", "apply_adjustment": true},
	} {
		t.Run(name, func(t *testing.T) {
			record(t, fields, 422, "VALIDATION_FAILED")
			if got := stored(); got != "100000 60000 1 0" {
				t.Fatal("a refused movement changed the stock", got)
			}
		})
	}
	record(t, map[string]any{"kind": "RECEIPT", "quantity_milli": 100000, "amount_centavos": 0}, 200, "")
	record(t, map[string]any{"kind": "RECONCILE", "measured_milli": 0, "apply_adjustment": true, "reason": "Synthetic measurement"}, 200, "")
	if got := stored(); got != "0 0 3 1" {
		t.Fatal("explicit zeros", got)
	}
}

// B-BR-EMP-572: an overdrawn tank is measured before fuel enters it, so an empty
// tank never keeps value, and a command that waited for another one of the same
// tank counts with what that one left.
func TestStockCommandsKeepTheTankExact(t *testing.T) {
	x := payableHTTP(t)
	tank := func(name string) string {
		return x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": name, "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000, "allow_negative": true}), 200, "")["tank"].(map[string]any)["id"].(string)
	}
	// A tank is of one product, in the unit of that product.
	for product, unit := range map[string]string{"ETHANOL": "L", "CNG": "M3", "ELECTRIC_DC": "KWH"} {
		save := func(more map[string]any, status int, code string) map[string]any {
			body := advanceCommand(t, 0, map[string]any{"name": "Synthetic " + product, "product": product, "capacity_milli": 5000000})
			maps.Copy(body, more)
			return x.ask(t, x.owner, "/stock/tanks/save", body, status, code)
		}
		for _, wrong := range []string{"L", "M3", "KWH"} {
			if wrong != unit {
				save(map[string]any{"unit": wrong}, 422, "VALIDATION_FAILED")
			}
		}
		if got := save(nil, 200, "")["tank"].(map[string]any); got["product"] != product || got["unit"] != unit {
			t.Fatal("unit of the tank", got)
		}
	}
	source, other := tank("Synthetic source"), tank("Synthetic destination")
	command := func(tank, kind string, fields map[string]any) map[string]any {
		body := advanceCommand(t, 0, fields)
		body["tank_id"], body["product"], body["kind"], body["asset_id"] = tank, "DIESEL_S10", kind, x.vehicle.AssetID
		return body
	}
	record := func(tank, kind string, fields map[string]any, status int, code string) {
		t.Helper()
		x.ask(t, x.owner, "/stock/movements/record", command(tank, kind, fields), status, code)
	}
	holds := func(tank, want string) {
		t.Helper()
		if got := x.value(t, `SELECT concat_ws(' ',quantity_milli,value_centavos) FROM org_fuel_tanks WHERE org_id=$1 AND id=$2`, tank); got != want {
			t.Fatalf("the tank holds %s, want %s", got, want)
		}
	}
	record(source, "RECEIPT", map[string]any{"quantity_milli": 10000, "amount_centavos": 6000}, 200, "")
	record(other, "RECEIPT", map[string]any{"quantity_milli": 1000, "amount_centavos": 700}, 200, "")
	record(other, "DISPENSE", map[string]any{"quantity_milli": 6000}, 200, "")
	holds(other, "-5000 0")
	move := map[string]any{"counterpart_tank_id": other, "quantity_milli": 5000}
	record(source, "TRANSFER", move, 422, "VALIDATION_FAILED")
	record(other, "RECEIPT", map[string]any{"quantity_milli": 5000, "amount_centavos": 3000}, 422, "VALIDATION_FAILED")
	record(other, "RECONCILE", map[string]any{"measured_milli": 0, "apply_adjustment": true, "reason": "Synthetic measurement"}, 200, "")
	holds(other, "0 0")
	record(source, "TRANSFER", move, 200, "")
	holds(source, "5000 3000")
	holds(other, "5000 3000")

	// Another command of the same tank commits while this one waits for its row.
	behind := func(tank, change string, body map[string]any) int {
		t.Helper()
		tx, err := x.f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
		// Without the trigger only the row of the tank is locked, not the company.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), `UPDATE org_fuel_tanks SET `+change+`,revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, tank); err != nil {
			t.Fatal(err)
		}
		status := make(chan int, 1)
		go func() {
			status <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+"/stock/movements/record", body)
		}()
		// Every login is watched, because the runtime role of a run can be another one.
		for waiting, until := false, time.Now().Add(time.Minute); !waiting; time.Sleep(5 * time.Millisecond) {
			if err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, int(tx.Conn().PgConn().PID())).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if len(status) > 0 || time.Now().After(until) {
				t.Fatal("the command did not wait for the tank")
			}
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		return <-status
	}
	if got := behind(source, "quantity_milli=1000,value_centavos=600", command(source, "TRANSFER", move)); got != 409 {
		t.Fatal("a transfer counted with fuel that had left", got)
	}
	holds(source, "1000 600")
	holds(other, "5000 3000")
	if got := behind(other, "quantity_milli=7000,value_centavos=4000", command(source, "TRANSFER", map[string]any{"counterpart_tank_id": other, "quantity_milli": 1000})); got != 200 {
		t.Fatal("transfer after another command of the destination", got)
	}
	holds(source, "0 0")
	holds(other, "8000 4600")
}

// BR-TIME-004, BR-MAINT-030: the cost of a closed work order and of an internal
// fueling belongs to the local day of the asset's unit, and so does the month
// whose lock refuses it.
func TestWorkOrderAndDispenseCostsFollowTheUnitDay(t *testing.T) {
	x := payableHTTP(t)
	now := x.declaredNow(t).UTC()
	first := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	// East of the company and west of UTC, so the three differ at night.
	const zone = "America/Noronha"
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET time_zone=$3,revision=revision+1 WHERE org_id=$1 AND id=(SELECT unit_id FROM org_asset_unit_periods WHERE org_id=$1 AND asset_id=$2 AND valid_to IS NULL)`, x.org, x.vehicle.AssetID, zone); err != nil {
		t.Fatal(err)
	}
	if company := x.value(t, `SELECT (($2::timestamptz AT TIME ZONE time_zone)::date)::text FROM organizations WHERE org_id=$1`, first.Add(3*time.Hour)); company != first.AddDate(0, 0, -1).Format(time.DateOnly) {
		t.Fatal("the company is not west of the unit", company)
	}
	plant := func(statement string, args ...any) {
		t.Helper()
		if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), statement, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	plant(`UPDATE org_asset_unit_periods SET valid_from=$3 WHERE org_id=$1 AND asset_id=$2 AND valid_to IS NULL`, x.org, x.vehicle.AssetID, first.AddDate(-1, 0, 0))
	tank := x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": "Synthetic tank", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000}), 200, "")["tank"].(map[string]any)["id"].(string)
	x.ask(t, x.owner, "/stock/movements/record", advanceCommand(t, 0, map[string]any{"kind": "RECEIPT", "tank_id": tank, "product": "DIESEL_S10", "quantity_milli": 100000, "amount_centavos": 60000}), 200, "")
	x.ask(t, x.owner, "/finance/periods/"+first.AddDate(0, -1, 0).Format("2006-01")+"/close", advanceCommand(t, 1, nil), 200, "")

	expense := map[string]func(t *testing.T, at time.Time, status int, code string) any{
		"work order": func(t *testing.T, at time.Time, status int, code string) any {
			order := onboardingID(t)
			plant(`INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,approved_cents,lines_json,paid_cents,completed_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','COMPLETED',$4,10000,'[{"kind":"PART","quantity_milli":1000,"unit_price_milli":100000}]',10000,$5)`, x.org, order, x.vehicle.AssetID, x.owner.member, at)
			got, _ := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 1, map[string]any{"action": "CLOSE", "work_order_id": order}), status, code)["result"].(map[string]any)
			return got["expense_id"]
		},
		"dispense": func(t *testing.T, at time.Time, status int, code string) any {
			got, _ := x.ask(t, x.owner, "/stock/movements/record", advanceCommand(t, 0, map[string]any{"kind": "DISPENSE", "tank_id": tank, "product": "DIESEL_S10", "quantity_milli": 1000,
				"asset_id": x.vehicle.AssetID, "fill": "FULL", "occurred_at": at.Format(time.RFC3339)}), status, code)["result"].(map[string]any)
			movement, _ := got["movement"].(map[string]any)
			return movement["expense_id"]
		},
	}
	for name, spend := range expense {
		t.Run(name, func(t *testing.T) {
			t.Run("last evening of the locked month", func(t *testing.T) { spend(t, first.Add(time.Hour), 409, "PERIOD_LOCKED") })
			for moment, c := range map[string]struct {
				at  time.Time
				day time.Time
			}{
				"first night of the open month":  {first.Add(3 * time.Hour), first},
				"last evening of the open month": {first.AddDate(0, 1, 0).Add(time.Hour), first.AddDate(0, 1, -1)},
			} {
				t.Run(moment, func(t *testing.T) {
					id := spend(t, c.at, 200, "")
					if got := x.value(t, `SELECT reporting_day::text FROM org_operating_cost_entries WHERE org_id=$1 AND id=$2`, id); got != c.day.Format(time.DateOnly) {
						t.Fatal("reporting day", got, c.day)
					}
				})
			}
		})
	}
	if got := x.value(t, `SELECT string_agg(f.reporting_day::text,',' ORDER BY f.occurred_at) FROM org_internal_fuelings f JOIN org_operating_cost_entries c ON (c.org_id,c.source_id,c.reporting_day)=(f.org_id,f.id,f.reporting_day) WHERE f.org_id=$1`); got != first.Format(time.DateOnly)+","+first.AddDate(0, 1, -1).Format(time.DateOnly) {
		t.Fatal("internal fueling days", got)
	}
	// At 03:00 UTC the first dispense belongs to the new month in the
	// operating unit but still to the closed month at headquarters.
	checkStatementDay(t, x.legalFixtureState, x.vehicle.AssetID, first.Format(time.DateOnly), true)
	checkStatementDay(t, x.legalFixtureState, x.vehicle.AssetID, first.AddDate(0, 0, -1).Format(time.DateOnly), false)
}
