//go:build integration

package adapters_test

import (
	"bytes"
	"io/fs"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// EMP-FUEL-004, B-BR-EMP-744..745: the company links the place a driver typed
// to one of its suppliers. The fueling and the public catalog never change.
func TestFuelingPlaceLinkThroughCompanyHTTP(t *testing.T) {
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
	fx, d := x.deviceFixtureState, x.syncFixtureState
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: fx.f.RuntimePool(t, 4), Accounts: fx.accounts}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	signed := meterIntakeHTTPFixture{syncFixtureState: d, server: server, path: base + "/sync/operations"}
	person := func(role, scope string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, p, role, scope, "ACTIVE")
		return p
	}
	owner, finance, approver, auditor := person("OWNER", "ORG"), person("FINANCE", "ORG"), person("APPROVER", "ORG"), person("AUDITOR", "ORG")
	fuelingRightsSince(t, fx.f, org, time.Hour)
	call := func(p matrixPerson, path string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, p, base+path, body, status, code, "", nil)
	}
	command := func(fields map[string]any) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}
		for key, value := range fields {
			body[key] = value
		}
		return body
	}
	supplier := func(name string) string {
		t.Helper()
		return call(owner, "/fleet/suppliers/create", command(map[string]any{"kinds": []string{"STATION"}, "name": name}), 201, "")["supplier_id"].(string)
	}
	total := 100
	fueling := func(place any) string {
		t.Helper()
		total++
		op := x.op(t, d, x.declaredNow(t).Add(-time.Minute), func(e, p map[string]any) {
			missing("Synthetic paper note")(e, p)
			p["quantity"], p["paid_total"], p["unit_price"], p["unit_price_text"], p["place"] = "1"+strings.Repeat("0", 4), "7"+string(rune('0'+total%10)), nil, nil, place
		})
		if ack := signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("fueling refused", ack.Result(), ack.Code())
		}
		return op.Snapshot().Entity.ID
	}
	read := func(p matrixPerson, id string) (map[string]any, bool) {
		t.Helper()
		view := call(p, "/fuelings/"+id+"/review/read", map[string]any{}, 200, "")
		if err := document.Components.Schemas["EnterpriseFuelingReviewView"].Value.VisitJSON(view); err != nil {
			t.Fatal("the review detail violates its contract", err)
		}
		return view["place"].(map[string]any), view["place_linkable"].(bool)
	}
	stored := func() string {
		t.Helper()
		var v string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM org_fuelings f),(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM org_expenses e),
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r),(SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM directory_stations s))::text`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	named, blank := fueling(map[string]any{"kind": "NOT_FOUND", "name": "Posto da serra"}), fueling(nil)
	north, south := supplier("Posto Norte"), supplier("Posto Sul")
	before := stored()

	if place, may := read(owner, named); !may || len(place) != 2 || place["typed_name"] != "Posto da serra" || place["link_revision"] != float64(0) {
		t.Fatal("an unlinked place", place, may)
	}
	if place, _ := read(owner, blank); place["typed_name"] != "" {
		t.Fatal("a place was invented", place)
	}
	path := "/fuelings/" + named + "/place/link"
	link := func(revision int, supplier string) map[string]any {
		return command(map[string]any{"link_revision": revision, "supplier_id": supplier})
	}
	first := link(0, north)
	got := call(finance, path, first, 200, "")
	if err := document.Components.Schemas["EnterpriseFuelingPlaceLinked"].Value.VisitJSON(got); err != nil || got["link_revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("place not linked", got, err)
	}
	if got := call(finance, path, first, 200, ""); got["replayed"] != true || got["link_revision"] != float64(1) {
		t.Fatal("the link did not replay", got)
	}
	reused := link(0, south)
	reused["operation_id"] = first["operation_id"]
	call(finance, path, reused, 409, "OPERATION_ID_REUSED")
	if place, _ := read(owner, named); place["supplier_id"] != north || place["supplier_name"] != "Posto Norte" || place["typed_name"] != "Posto da serra" {
		t.Fatal("the linked place", place)
	}

	// A stale form, an unknown or archived supplier and an incomplete body.
	call(owner, path, link(0, south), 409, "CONFLICT")
	call(owner, path, link(1, north), 422, "VALIDATION_FAILED")
	call(owner, path, link(1, onboardingID(t)), 422, "VALIDATION_FAILED")
	call(owner, path, link(-1, south), 422, "VALIDATION_FAILED")
	call(owner, path, link(1, "station"), 422, "VALIDATION_FAILED")
	call(owner, path, command(map[string]any{"link_revision": 1}), 422, "VALIDATION_FAILED")
	call(owner, path, command(map[string]any{"supplier_id": south}), 422, "VALIDATION_FAILED")
	call(owner, "/fuelings/"+onboardingID(t)+"/place/link", link(0, south), 404, "NOT_FOUND")
	var foreign string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT org_id::text FROM organizations WHERE org_id<>$1 LIMIT 1`, org).Scan(&foreign); err != nil {
		foreign = onboardingID(t)
	}
	matrixCall(t, fx, router, owner, "/v1/orgs/"+foreign+path, link(1, south), 404, "NOT_FOUND", "", nil)
	call(owner, "/fleet/suppliers/"+south+"/archive", command(map[string]any{"revision": 1}), 200, "")
	call(owner, path, link(1, south), 422, "VALIDATION_FAILED")

	// A reviewer without the supplier right reads the link and cannot change it.
	if place, may := read(approver, named); may || place["supplier_id"] != north {
		t.Fatal("reviewer without the supplier right", place, may)
	}
	for _, p := range []matrixPerson{approver, auditor} {
		matrixCall(t, fx, router, p, base+path, link(1, ""), 403, "FORBIDDEN", "fleet.supplier.manage", nil)
	}

	// Two people decide at once: one link enters, the other sees a conflict.
	east, west := supplier("Posto Leste"), supplier("Posto Oeste")
	statuses := make([]int, 2)
	var wait sync.WaitGroup
	for i, choice := range []string{east, west} {
		body, p := link(1, choice), []matrixPerson{owner, finance}[i]
		wait.Add(1)
		go func() { defer wait.Done(); statuses[i] = matrixCallStatus(t, fx, router, p, base+path, body) }()
	}
	wait.Wait()
	if statuses[0]+statuses[1] != 200+409 {
		t.Fatal("two links at once", statuses)
	}

	// An archived supplier stays on the fueling, and the link can be removed.
	place, _ := read(owner, named)
	call(owner, "/fleet/suppliers/"+place["supplier_id"].(string)+"/archive", command(map[string]any{"revision": 1}), 200, "")
	if kept, _ := read(owner, named); kept["supplier_name"] != place["supplier_name"] {
		t.Fatal("an archived supplier left the record", kept)
	}
	call(owner, path, link(2, ""), 200, "")
	if place, _ := read(owner, named); len(place) != 2 || place["link_revision"] != float64(3) {
		t.Fatal("the link was not removed", place)
	}
	if stored() != before {
		t.Fatal("the link changed a fueling, a cost, a review or the public catalog")
	}
	var history, audited int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_fueling_place_links WHERE org_id=$1 AND fueling_id=$2),(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fueling.place.linked' AND target_id=$2)`, org, named).Scan(&history, &audited); err != nil || history != 3 || audited != 3 {
		t.Fatal("link history", history, audited, err)
	}
	for _, statement := range []string{`UPDATE org_fueling_place_links SET supplier_id=NULL`, `DELETE FROM org_fueling_place_links`, `TRUNCATE org_fueling_place_links`} {
		if err := unitSchemaExec(t, fx.legalFixtureState, statement); err == nil {
			t.Fatal("the history accepts", statement)
		}
	}
}

// A failed upgrade changes nothing, stored fuelings start without a link and
// the previous image accepts the new head.
func TestFuelingPlaceUpgradeKeepsFuelings(t *testing.T) {
	const migration = "000348_organization_fueling_places.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	fuelingRightsSince(t, f, x.scope.OrgID().String(), time.Hour)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), func(e, p map[string]any) {
		missing("Synthetic paper note")(e, p)
		p["place"] = map[string]any{"kind": "NOT_FOUND", "name": "Posto da serra"}
	})
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 0, 0)
	image := func() string {
		t.Helper()
		var v string
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_agg(to_jsonb(f) ORDER BY id)::text FROM org_fuelings f`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := image()
	dsn := migratorRole(t, f, "_place", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON org_fuelings,org_suppliers,org_audit_events,org_memberships TO $role;GRANT EXECUTE ON FUNCTION org_supplier_choice() TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('org_fueling_place_links') IS NULL AND to_regprocedure('org_fueling_place_guard()') IS NULL AND to_regprocedure('org_fueling_place_keep()') IS NULL`).Scan(&clean); err != nil || !clean {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000348" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM org_fueling_place_links)`).Scan(&clean); err != nil || !clean || image() != before {
		t.Fatal("the upgrade changed a stored fueling", err)
	}
}
