//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
)

// BR-KPI-002, BR-EXP-001/002. The dashboard and the files built after a
// correction must use the same signed sources and each request's cutoff.
func TestApprovedExpenseBasisInKPIAndExports(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	opts := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{46}, 32), Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t)}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(opts)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]jobs.Handler{}
	for _, h := range handlers {
		active[h.Kind()] = h
	}
	dispatcher := jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Kind: exportpg.BuildKind, Handlers: active, WorkerID: "approved-cost-test", LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	author := incidentLogin(t, x.syncFixtureState.person, router)
	base := "/v1/orgs/" + x.scope.OrgID().String()
	post := func(who matrixPerson, path string, body map[string]any, status int) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, body, status, "", "", nil)
	}
	overview := func(include bool) map[string]map[string]any {
		t.Helper()
		data := post(owner, "/intelligence/kpis/overview", map[string]any{"dimension": "ORG", "include_pending": include}, 200)["overview"].(map[string]any)
		out := map[string]map[string]any{}
		for _, entry := range data["values"].([]any) {
			item := entry.(map[string]any)
			out[item["indicator_id"].(string)] = item
		}
		return out
	}
	request := func(kind string) string {
		t.Helper()
		res := post(owner, "/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{}}, 202)
		return res["export"].(map[string]any)["export_id"].(string)
	}
	download := func(id string) []byte {
		t.Helper()
		path := "/reports/exports/" + id
		grant := post(owner, path+"/access", map[string]any{}, 200)
		content := post(owner, path+"/content", map[string]any{"capability": grant["capability"]}, 200)
		data, err := base64.StdEncoding.DecodeString(content["content_base64"].(string))
		if err != nil || len(data) == 0 {
			t.Fatal("missing private export", err)
		}
		return data
	}
	parseCSV := func(id string) [][]string {
		t.Helper()
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(download(id)), "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return records
	}
	decide := func(path, kind, reason string, sequence int) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind, "reason": reason}
		post(owner, path+"/review/decide", body, 200)
	}
	now := x.declaredNow(t)
	direct := func(at time.Time) string {
		t.Helper()
		op := x.directOp(t, x.syncFixtureState, at, nil)
		receipt, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, receipt, err)
		return "/expenses/" + op.Snapshot().Entity.ID
	}
	cost := direct(now)
	rejected := direct(now.Add(time.Microsecond))
	fuel := x.op(t, x.syncFixtureState, now, nil)
	ack, err := x.process(t, x.syncFixtureState, fuel)
	x.accepted(t, fuel, ack, err, 0, 1)
	fueling := "/fuelings/" + fuel.Snapshot().Entity.ID
	decide(cost, "OPEN", "", 1)
	decide(rejected, "OPEN", "", 1)
	decide(rejected, "REJECT", "Synthetic duplicate", 2)
	initial := overview(false)
	if initial["IND-001"]["display_value"] != "0" || initial["IND-008"]["display_value"] != "0" || initial["IND-008"]["pending_count"] != float64(2) || initial["IND-013"]["display_value"] != "2" {
		t.Fatal("unapproved or rejected amounts included, or pending work lost")
	}
	withPending := overview(true)
	if kpi := withPending["IND-008"]; kpi["display_value"] != "98600" || kpi["pending_centavos"] != "98600" || !strings.Contains(kpi["name_pt"].(string), "inclui pendentes") {
		t.Fatal("pending company amount mislabeled or double-counted")
	}
	decide(cost, "RETURN", "Synthetic partial company share", 2)
	if overview(true)["IND-008"]["display_value"] != "97350" {
		t.Fatal("returned expense remained pending")
	}
	post(author, cost+"/mine/resubmit", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "category": "MAINTENANCE", "payer": "EMPLOYEE", "paid_centavos": "1100", "company_centavos": "800"}, 200)
	decide(cost, "OPEN", "", 4)
	before := request("fin.accounting_competence.csv")
	beforePDF := request("rpt.period_summary.pdf")
	decide(cost, "APPROVE", "", 5)
	decide(fueling, "OPEN", "", 1)
	decide(fueling, "APPROVE", "", 2)
	approved := overview(false)
	if approved["IND-001"]["display_value"] != "97350" || approved["IND-008"]["display_value"] != "98150" || approved["IND-008"]["approved_count"] != float64(2) || approved["IND-008"]["pending_count"] != float64(0) || approved["IND-011"]["display_value"] != "800" || approved["IND-013"]["display_value"] != "0" {
		t.Fatal("approved figures do not match the corrected company share")
	}
	if approved["IND-003"]["status"] != "INSUFFICIENT_DATA" {
		t.Fatal("a single fill cannot establish consumption")
	}
	runPair := func() {
		t.Helper()
		for range 2 {
			if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
				t.Fatal("cost export worker", found, err)
			}
		}
	}
	runPair()
	after := request("fin.accounting_competence.csv")
	afterPDF := request("rpt.period_summary.pdf")
	runPair()
	if len(parseCSV(before)) != 1 {
		t.Fatal("later decision leaked into older CSV")
	}
	rows := parseCSV(after)
	if len(rows) != 3 {
		t.Fatal("missing or repeated approved source", len(rows))
	}
	amounts := map[string]string{}
	for _, row := range rows[1:] {
		if len(row) != 10 || row[9] != "APPROVED" {
			t.Fatal("invalid approved row")
		}
		amounts[row[2]] = row[3] + "/" + row[7] + "/" + row[8]
	}
	if amounts["DIRECT"] != "MAINTENANCE/1100/800" || amounts["FUELING"] != "FUEL/97350/97350" {
		t.Fatal("CSV lost exact source amounts")
	}
	if !bytes.Contains(download(beforePDF), []byte("Approved operating cost: 0 centavos")) || !bytes.Contains(download(afterPDF), []byte("Approved operating cost: 98150 centavos")) {
		t.Fatal("summary crossed cutoff or included pending costs")
	}

	// BR-FUEL-025..032. A partial purchase belongs to the span even
	// when the closing anchor was approved first.
	purchase := func(fill, quantity, paid, reading string) string {
		t.Helper()
		op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
			p["fill"], p["quantity"], p["paid_total"] = fill, quantity, paid
			p["reading"].(map[string]any)["value"] = reading
		})
		ack, err := x.process(t, x.syncFixtureState, op)
		x.accepted(t, op, ack, err, 0, 1)
		return "/fuelings/" + op.Snapshot().Entity.ID
	}
	partial := purchase("PARTIAL", "20000", "12980", "184290000")
	closing := purchase("FULL", "30000", "19470", "184490000")
	decide(closing, "OPEN", "", 1)
	decide(closing, "APPROVE", "", 2)
	if item := overview(true)["IND-003"]; item["status"] != "INSUFFICIENT_DATA" || item["excluded_count"] != float64(1) {
		t.Fatal("a pending purchase was skipped inside a closed span", item)
	}
	decide(partial, "OPEN", "", 1)
	decide(partial, "APPROVE", "", 2)
	closed := overview(false)
	for id, want := range map[string]string{"IND-002": "200000", "IND-003": "6.00", "IND-004": "16.67", "IND-006": "108"} {
		if item := closed[id]; item["status"] != "COMPUTED" || item["display_value"] != want {
			t.Fatal("unexpected volume, ratio or cost", id, item)
		}
	}
	if item := closed["IND-003"]; item["approved_count"] != float64(1) || item["excluded_count"] != float64(0) || item["numerator"] != float64(300000) || item["denominator"] != float64(50000) || item["sample_small"] != true {
		t.Fatal("closed-interval basis", item)
	}

	// BR-KPI-009/010. A scoped query never echoes the company total,
	// even on an asset or operating unit with no eligible facts.
	const kpiPath = "/intelligence/kpis/overview"
	emptyUnit := allocationUnit(t, x.legalFixtureState, "KPI2")
	for _, test := range []struct{ dim, id, cost, ratio string }{
		{"ASSET", x.vehicle.AssetID, "130600", "6.00"},
		{"ASSET", x.installed.AssetID, "0", ""},
		{"UNIT", x.unit, "130600", "6.00"},
		{"UNIT", emptyUnit, "0", ""},
	} {
		data := post(owner, kpiPath, map[string]any{"dimension": test.dim, "dimension_id": test.id}, 200)["overview"].(map[string]any)
		if data["dimension_id"] != test.id || data["dimension"] != test.dim {
			t.Fatal("missing KPI scope", test.dim)
		}
		values := map[string]map[string]any{}
		for _, v := range data["values"].([]any) {
			row := v.(map[string]any)
			values[row["indicator_id"].(string)] = row
		}
		if k := values["IND-008"]; k["display_value"] != test.cost {
			t.Fatal("cross-dimension cost", test.dim, k)
		}
		if k := values["IND-003"]; test.ratio == "" && k["status"] != "INSUFFICIENT_DATA" || test.ratio != "" && k["display_value"] != test.ratio {
			t.Fatal("cross-dimension consumption", test.dim, k)
		}
		if k := values["IND-015"]; k["status"] != "INSUFFICIENT_DATA" || k["display_value"] != nil {
			t.Fatal("unscoped organization-wide figure under a scoped label")
		}
	}
	historical := post(owner, kpiPath, map[string]any{"period_start": "2001-01-01", "period_end": "2001-01-02"}, 200)["overview"].(map[string]any)
	for _, entry := range historical["values"].([]any) {
		row := entry.(map[string]any)
		if row["indicator_id"] == "IND-008" && row["display_value"] != "0" || row["indicator_id"] == "IND-003" && row["status"] != "INSUFFICIENT_DATA" {
			t.Fatal("outside reporting period", row)
		}
	}
	for _, payload := range []map[string]any{
		{"dimension": "UNIT"}, {"dimension": "ASSET", "dimension_id": "bogus"},
		{"dimension": "ORG", "dimension_id": x.vehicle.AssetID}, {"period_start": "2026-02-30"},
		{"period_start": "2026-05-02", "period_end": "2026-04-29"},
	} {
		matrixCall(t, fx, router, owner, base+kpiPath, payload, 422, "VALIDATION_FAILED", "", nil)
	}
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := foreign.onboarding.Repository.ActivateOrganization(t.Context(), foreign.scope, foreign.actor, foreign.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	foreignUnit := allocationUnit(t, foreign, "KPI3")
	foreignAsset, _ := lifecycleAssetIn(t, foreign, x.assets, foreignUnit, fleet.Active)
	for dim, id := range map[string]string{"UNIT": foreignUnit, "ASSET": foreignAsset} {
		matrixCall(t, fx, router, owner, base+kpiPath, map[string]any{"dimension": dim, "dimension_id": id}, 404, "NOT_FOUND", "", nil)
	}
}
