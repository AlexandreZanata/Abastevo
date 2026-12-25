//go:build integration

package adapters_test

import (
	"encoding/json"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// BUC-EMP-368 through the composed company entry with the runtime role of the
// release: how a vehicle is held, the refusals and who sees it.
func TestAssetTenuresThroughComposedCompanyHTTP(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	person := func(role, scope string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, p, role, scope, "ACTIVE")
		return p
	}
	manager, reader, finance, auditor := person("FLEET_MANAGER", "ORG"), person("APPROVER", "ORG"), person("FINANCE", "ORG"), person("AUDITOR", "ORG")
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	root := base + "/fleet/assets/" + x.vehicle.AssetID + "/tenures"
	call := func(p matrixPerson, path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, p, path, body, status, code, "", nil)
	}
	command := func(fields map[string]any) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "expected_tenure_id": ""}
		for key, value := range fields {
			body[key] = value
		}
		return body
	}
	periods := func(p matrixPerson) []any {
		t.Helper()
		return call(p, root+"/list", map[string]any{}, 200, "")["items"].([]any)
	}
	lessor := onboardingID(t)
	call(owner, base+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": lessor, "kinds": []string{"LESSOR"}, "name": "Locadora Sul", "document": "529.982.247-25", "contact": "Balcão"}, 201, "")
	if got := periods(manager); len(got) != 0 {
		t.Fatal("an asset without a record is owned", got)
	}

	// AC3 and the start of a period.
	now := time.Now().UTC().Truncate(time.Microsecond)
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	for name, fields := range map[string]map[string]any{
		"held from nobody":        {"kind": "RENTED"},
		"owned from a supplier":   {"kind": "OWNED", "supplier_id": lessor},
		"unknown supplier":        {"kind": "RENTED", "supplier_id": onboardingID(t)},
		"unknown kind":            {"kind": "BORROWED", "supplier_id": lessor},
		"start in the future":     {"kind": "RENTED", "supplier_id": lessor, "starts_at": at(time.Hour)},
		"end before the start":    {"kind": "RENTED", "supplier_id": lessor, "expected_end": "2020-01-01"},
		"unreal day":              {"kind": "RENTED", "supplier_id": lessor, "expected_end": "2027-02-30"},
		"control in the contract": {"kind": "RENTED", "supplier_id": lessor, "contract_reference": "a\u0007b"},
	} {
		t.Run(name, func(t *testing.T) {
			matrixCall(t, fx, router, manager, root+"/change", command(fields), 422, "VALIDATION_FAILED", "", nil)
		})
	}
	missing := command(map[string]any{"kind": "OWNED"})
	delete(missing, "expected_tenure_id")
	call(manager, root+"/change", missing, 422, "VALIDATION_FAILED")
	call(manager, root+"/change", command(map[string]any{"kind": "OWNED", "ends_at": at(0)}), 400, "MALFORMED")

	rent := command(map[string]any{"kind": "RENTED", "supplier_id": lessor, "contract_reference": " 12/2026 ", "starts_at": at(-48 * time.Hour), "expected_end": now.AddDate(1, 0, 0).Format("2006-01-02")})
	if got := call(manager, root+"/change", rent, 201, ""); got["replayed"] != false || got["tenure_id"] != rent["operation_id"] || got["starts_at"] != at(-48*time.Hour) {
		t.Fatal("tenure not recorded", got)
	}
	if got := call(manager, root+"/change", rent, 201, ""); got["replayed"] != true {
		t.Fatal("no replay")
	}
	first := rent["operation_id"].(string)
	rent["kind"] = "LEASED"
	call(manager, root+"/change", rent, 409, "OPERATION_ID_REUSED")
	call(manager, root+"/change", command(map[string]any{"kind": "OWNED"}), 409, "CONFLICT")
	call(manager, root+"/change", command(map[string]any{"kind": "OWNED", "expected_tenure_id": first, "starts_at": at(-48 * time.Hour)}), 422, "VALIDATION_FAILED")
	bought := command(map[string]any{"kind": "OWNED", "expected_tenure_id": first})
	started := call(manager, root+"/change", bought, 201, "")["starts_at"]

	// AC2 and AC4: periods touch; the reader sees the name, never the document.
	got := periods(reader)
	if len(got) != 2 || got[0].(map[string]any)["kind"] != "OWNED" || got[0].(map[string]any)["ends_at"] != nil || got[0].(map[string]any)["supplier_name"] != nil {
		t.Fatal("current period", got)
	}
	if v := got[1].(map[string]any); v["tenure_id"] != first || v["kind"] != "RENTED" || v["ends_at"] != started || v["starts_at"] != at(-48*time.Hour) || v["supplier_id"] != lessor || v["supplier_name"] != "Locadora Sul" || v["contract_reference"] != "12/2026" || v["expected_end"] != rent["expected_end"] || len(v) != 9 {
		t.Fatal("previous period", v)
	}
	page := call(reader, root+"/list", map[string]any{"limit": 1}, 200, "")
	rest := call(reader, root+"/list", map[string]any{"limit": 1, "cursor": page["next_cursor"]}, 200, "")
	if v := rest["items"].([]any); len(v) != 1 || v[0].(map[string]any)["tenure_id"] != first || rest["next_cursor"] != "" {
		t.Fatal("second page", rest)
	}
	call(reader, root+"/list", map[string]any{"limit": 2, "cursor": page["next_cursor"]}, 400, "MALFORMED")

	// An archived supplier stays on the history and leaves the choices.
	call(owner, base+"/fleet/suppliers/"+lessor+"/archive", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	call(manager, root+"/change", command(map[string]any{"kind": "LOANED", "supplier_id": lessor, "expected_tenure_id": bought["operation_id"]}), 422, "VALIDATION_FAILED")
	if got := periods(reader); len(got) != 2 || got[1].(map[string]any)["supplier_name"] != "Locadora Sul" {
		t.Fatal("history lost its counterpart", got)
	}

	matrixCall(t, fx, router, auditor, root+"/list", map[string]any{}, 403, "FORBIDDEN", "fleet.asset.read", nil)
	for _, p := range []matrixPerson{reader, finance, auditor} {
		matrixCall(t, fx, router, p, root+"/change", command(map[string]any{"kind": "OWNED"}), 403, "FORBIDDEN", "fleet.asset.manage", nil)
	}
	for _, path := range []string{"/change", "/list"} {
		body := map[string]any{}
		if path == "/change" {
			body = command(map[string]any{"kind": "OWNED"})
		}
		call(manager, base+"/fleet/assets/"+onboardingID(t)+"/tenures"+path, body, 404, "NOT_FOUND")
		call(manager, "/v1/orgs/"+onboardingID(t)+"/fleet/assets/"+x.vehicle.AssetID+"/tenures"+path, body, 404, "NOT_FOUND")
	}
	var events, leaked int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE to_jsonb(a)::text ~ '(Locadora|12/2026|52998224725)') FROM org_audit_events a WHERE a.org_id=$1 AND a.action='fleet.tenure.changed'`, org).Scan(&events, &leaked); err != nil || events != 2 || leaked != 0 {
		t.Fatal("audit", events, leaked, err)
	}
}

// AC1: whatever the order of the attempts, each instant has one tenure; two
// people changing it at once leave one change.
func TestAssetTenuresHaveNoGapAndNoOverlap(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	manager := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, manager, "FLEET_MANAGER", "ORG", "ACTIVE")
	lessor := onboardingID(t)
	matrixCall(t, fx, router, owner, base+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": lessor, "kinds": []string{"LESSOR"}, "name": "Locadora"}, 201, "", "", nil)
	root := base + "/fleet/assets/" + x.vehicle.AssetID + "/tenures"
	send := func(p matrixPerson, expected string, start time.Time, kind string) (func() int, string) {
		id := onboardingID(t)
		body := map[string]any{"schema_version": 1, "operation_id": id, "kind": kind, "expected_tenure_id": expected, "starts_at": start.UTC().Format(time.RFC3339Nano)}
		if kind != "OWNED" {
			body["supplier_id"] = lessor
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return func() int {
			r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+root+"/change", strings.NewReader(string(raw)))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", deviceTestOrigin)
			r.AddCookie(p.cookie)
			r.Header.Set("X-CSRF", p.csrf)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w.Code
		}, id
	}
	random := rand.New(rand.NewPCG(4, 1))
	start := time.Now().UTC().Add(-1000 * time.Hour).Truncate(time.Microsecond)
	kinds := []string{"OWNED", "LEASED", "RENTED", "THIRD_PARTY", "LOANED"}
	last, latest, accepted := "", time.Time{}, 0
	for range 30 {
		instant := start.Add(time.Duration(random.IntN(900)) * time.Hour)
		run, id := send(manager, last, instant, kinds[random.IntN(len(kinds))])
		code := run()
		if want := instant.After(latest); (code == 201) != want || !want && code != 422 {
			t.Fatal("start", instant, latest, code)
		}
		if code == 201 {
			last, latest, accepted = id, instant, accepted+1
		}
	}
	if accepted < 2 {
		t.Fatal("the sequence proved nothing", accepted)
	}
	for i := range 5 {
		instant := latest.Add(time.Duration(i+1) * time.Hour)
		one, a := send(manager, last, instant, "OWNED")
		two, b := send(owner, last, instant.Add(time.Minute), "RENTED")
		codes := make(chan [2]int, 2)
		go func() { codes <- [2]int{0, one()} }()
		go func() { codes <- [2]int{1, two()} }()
		first, second := <-codes, <-codes
		if first[1]+second[1] != 201+409 {
			t.Fatal("concurrent changes", first, second)
		}
		winner := first
		if second[1] == 201 {
			winner = second
		}
		last = []string{a, b}[winner[0]]
		accepted++
	}
	var rows, broken int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE sequence<>n OR previous>=starts_at) FROM(
SELECT sequence,starts_at,row_number() OVER w AS n,lag(starts_at) OVER w AS previous FROM org_asset_tenures WHERE org_id=$1 WINDOW w AS(ORDER BY sequence)) x`, org).Scan(&rows, &broken); err != nil || rows != accepted || broken != 0 {
		t.Fatal("history", rows, accepted, broken, err)
	}
	for _, limit := range []int{1, 7, 100} {
		var cursor any
		var after any
		seen := 0
		for {
			body := map[string]any{"limit": limit}
			if cursor != nil {
				body["cursor"] = cursor
			}
			page := matrixCall(t, fx, router, manager, root+"/list", body, 200, "", "", nil)
			for _, raw := range page["items"].([]any) {
				v := raw.(map[string]any)
				if v["ends_at"] != after {
					t.Fatal("a gap or an overlap", limit, seen, v, after)
				}
				after = v["starts_at"]
				seen++
			}
			if cursor = page["next_cursor"]; cursor == "" {
				break
			}
		}
		if seen != rows {
			t.Fatal("pages", limit, seen, rows)
		}
	}
}

const tenureMigration = "000342_organization_asset_tenures.sql"

// Populated previous head → 341: a failed attempt leaves nothing, the next one
// recovers and writes no stored asset, the previous image stays compatible,
// and the table keeps its own rules against the owner of the schema.
func TestAssetTenurePopulatedUpgradeAndSchemaRules(t *testing.T) {
	version := strings.SplitN(tenureMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > tenureMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != tenureMigration {
			previous[entry.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	fx := legalFixtureFor(t, f, onboarding, actor, flags)
	if _, _, err := fx.onboarding.Repository.ActivateOrganization(t.Context(), fx.scope, fx.actor, fx.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	org := fx.scope.OrgID().String()
	var unit string
	if err := f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_units WHERE org_id=$1`, org).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	asset, _ := lifecycleAssetIn(t, fx, reservationStore(t, fx), unit, fleet.Active)
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id)::text FROM org_assets x`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	broken := fstest.MapFS{}
	for name, file := range current {
		broken[name] = file
	}
	broken[tenureMigration] = &fstest.MapFile{Data: append(append([]byte{}, current[tenureMigration].Data...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_asset_tenures') IS NULL AND to_regproc('org_asset_tenure_guard') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&clean); err != nil || !clean {
		t.Fatal("failed migration left something behind", clean, err)
	}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatal("recovery", applied, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous image", err)
	}
	if snapshot() != before {
		t.Fatal("the migration rewrote stored assets")
	}

	exec := func(statement string, args ...any) error {
		return supplierAdminExec(t, f.Admin, org, statement, args...)
	}
	// Every refusal below is the table's; the audit row that a period needs is
	// borrowed from the activation, whose operation names no period.
	var event string
	if err := f.Admin.QueryRow(t.Context(), `SELECT operation_id::text FROM org_audit_events WHERE org_id=$1 ORDER BY operation_id LIMIT 1`, org).Scan(&event); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO org_asset_tenures(org_id,id,asset_id,sequence,kind,supplier_id,starts_at,expected_end,request_hash,actor_membership_id) VALUES($1,$2,$3,$4,$5,$6,clock_timestamp()+$7::interval,$8,repeat('a',64),$9)`
	refused := func(name, code, statement string, args ...any) {
		t.Helper()
		if err := exec(statement, args...); err == nil || !strings.Contains(err.Error(), "SQLSTATE "+code) {
			t.Fatal(name, err)
		}
	}
	refused("no audit", "23503", insert, org, onboardingID(t), asset, 1, "OWNED", nil, "-1 hour", nil, fx.member)
	refused("second before first", "55000", insert, org, event, asset, 2, "OWNED", nil, "-1 hour", nil, fx.member)
	refused("future", "23514", insert, org, event, asset, 1, "OWNED", nil, "1 hour", nil, fx.member)
	refused("unknown asset", "23503", insert, org, event, onboardingID(t), 1, "OWNED", nil, "-1 hour", nil, fx.member)
	refused("rented from nobody", "23514", insert, org, event, asset, 1, "RENTED", nil, "-1 hour", nil, fx.member)
	refused("unknown supplier", "23514", insert, org, event, asset, 1, "RENTED", onboardingID(t), "-1 hour", nil, fx.member)
	refused("owned until a day", "23514", insert, org, event, asset, 1, "OWNED", nil, "-1 hour", "2099-01-01", fx.member)
	if err := exec(insert, org, event, asset, 1, "OWNED", nil, "-1 hour", nil, fx.member); err != nil {
		t.Fatal(err)
	}
	refused("rewritten", "55000", `UPDATE org_asset_tenures SET kind='LEASED'`)
	refused("deleted", "55000", `DELETE FROM org_asset_tenures`)
	refused("truncated", "55000", `TRUNCATE org_asset_tenures`)
	var forced bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_asset_tenures'::regclass`).Scan(&forced); err != nil || !forced {
		t.Fatal("row security", forced, err)
	}
}
