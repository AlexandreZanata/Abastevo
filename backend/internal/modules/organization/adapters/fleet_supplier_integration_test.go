//go:build integration

package adapters_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BUC-EMP-367 through the composed company entry with the runtime role of the
// release: the registry, its refusals, who sees what, and the records that
// name a supplier.
func TestSuppliersThroughComposedCompanyHTTP(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	person := func(role string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, p, role, "ORG", "ACTIVE")
		return p
	}
	finance, reader, auditor := person("FINANCE"), person("APPROVER"), person("AUDITOR")
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	root := base + "/fleet/suppliers"
	call := func(p matrixPerson, path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, p, path, body, status, code, "", nil)
	}
	command := func(fields map[string]any) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}
		for key, value := range fields {
			body[key] = value
		}
		return body
	}
	list := func(p matrixPerson, filter map[string]any) []any {
		t.Helper()
		return call(p, root+"/list", filter, 200, "")["items"].([]any)
	}
	var station string
	if err := fx.f.Admin.QueryRow(t.Context(), `INSERT INTO directory_stations(id,display_name,state) VALUES($1,'POSTO 529.982.247-25 NORTE','MT') RETURNING id::text`, onboardingID(t)).Scan(&station); err != nil {
		t.Fatal(err)
	}
	catalog := func() string {
		t.Helper()
		var v string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT jsonb_agg(to_jsonb(s) ORDER BY id)::text FROM directory_stations s`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := catalog()

	// AC1 and AC3: an alphanumeric CNPJ, a catalog station and its replay.
	first := command(map[string]any{"kinds": []string{"WORKSHOP", "STATION"}, "name": "Beta Combustíveis", "document": "12.ABC.345/01DE-35", "municipality": "Sorriso", "state": "MT", "contact": "Balcão", "station_id": station})
	if got := call(finance, root+"/create", first, 201, ""); got["replayed"] != false || got["supplier_id"] != first["operation_id"] {
		t.Fatal("supplier not created")
	}
	if got := call(finance, root+"/create", first, 201, ""); got["replayed"] != true {
		t.Fatal("creation did not replay")
	}
	id := first["operation_id"].(string)
	first["name"] = "Outro nome"
	call(finance, root+"/create", first, 409, "OPERATION_ID_REUSED")
	// AC2: one document per supplier in use, whatever its punctuation.
	call(owner, root+"/create", command(map[string]any{"kinds": []string{"OTHER"}, "name": "Cópia", "document": "12ABC34501DE35"}), 409, "SUPPLIER_DOCUMENT_TAKEN")
	for name, fields := range map[string]map[string]any{
		"wrong check digits": {"kinds": []string{"OTHER"}, "name": "X", "document": "12ABC34501DE36"},
		"unknown station":    {"kinds": []string{"STATION"}, "name": "X", "station_id": onboardingID(t)},
		"station of a shop":  {"kinds": []string{"WORKSHOP"}, "name": "X", "station_id": station},
		"no kind":            {"kinds": []string{}, "name": "X"},
	} {
		t.Run(name, func(t *testing.T) {
			matrixCall(t, fx, router, owner, root+"/create", command(fields), 422, "VALIDATION_FAILED", "", nil)
		})
	}
	call(owner, root+"/create", command(map[string]any{"kinds": []string{"OTHER"}, "name": "X", "revision": 1}), 400, "MALFORMED")
	driver := command(map[string]any{"kinds": []string{"LESSOR"}, "name": "alfa locações", "document": "529.982.247-25", "contact": "Recado"})
	call(owner, root+"/create", driver, 201, "")
	lessor := driver["operation_id"].(string)

	items := list(finance, map[string]any{})
	if len(items) != 2 || items[0].(map[string]any)["supplier_id"] != lessor || items[1].(map[string]any)["supplier_id"] != id {
		t.Fatal("name order", items)
	}
	if v := items[0].(map[string]any); v["document"] != "***.***.***-25" || v["document_kind"] != "CPF" {
		t.Fatal("a CPF left the server", v["document"])
	}
	if v := items[1].(map[string]any); v["document"] != "12ABC34501DE35" || v["station_id"] != station || strings.Contains(v["station_name"].(string), "529") || v["revision"] != float64(1) {
		t.Fatal("supplier view", v)
	}
	for name, filter := range map[string]map[string]any{"kind": {"kind": "LESSOR"}, "part of the name": {"text": "LOCA"}, "whole document": {"text": "529.982.247-25"}} {
		if got := list(finance, filter); len(got) != 1 || got[0].(map[string]any)["supplier_id"] != lessor {
			t.Fatal("filter by", name, len(got))
		}
	}
	if got := list(finance, map[string]any{"text": "982"}); len(got) != 0 {
		t.Fatal("part of a document found a person")
	}
	page := call(finance, root+"/list", map[string]any{"limit": 1}, 200, "")
	rest := call(finance, root+"/list", map[string]any{"limit": 1, "cursor": page["next_cursor"]}, 200, "")
	if len(rest["items"].([]any)) != 1 || rest["items"].([]any)[0].(map[string]any)["supplier_id"] != id || rest["next_cursor"] != "" {
		t.Fatal("second page")
	}
	call(finance, root+"/list", map[string]any{"limit": 1, "kind": "LESSOR", "cursor": page["next_cursor"]}, 400, "MALFORMED")

	// AC4: names for who records, documents only for who maintains.
	for _, path := range []string{"/create", "/list"} {
		body := map[string]any{}
		if path == "/create" {
			body = command(map[string]any{"kinds": []string{"OTHER"}, "name": "X"})
		}
		for _, p := range []matrixPerson{reader, auditor} {
			matrixCall(t, fx, router, p, root+path, body, 403, "FORBIDDEN", "fleet.supplier.manage", nil)
		}
	}
	matrixCall(t, fx, router, auditor, root+"/names/list", map[string]any{}, 403, "FORBIDDEN", "fleet.asset.read", nil)
	names := call(reader, root+"/names/list", map[string]any{}, 200, "")["items"].([]any)
	if len(names) != 2 || len(names[0].(map[string]any)) != 4 || names[0].(map[string]any)["name"] != "alfa locações" {
		t.Fatal("names projection", names)
	}
	unit := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, unit, "FLEET_MANAGER", "UNIT", "ACTIVE")
	matrixCall(t, fx, router, unit, root+"/list", map[string]any{}, 403, "FORBIDDEN", "fleet.supplier.manage", nil)
	call(owner, "/v1/orgs/"+onboardingID(t)+"/fleet/suppliers/list", map[string]any{}, 404, "NOT_FOUND")
	foreign := onboardingID(t)
	call(owner, root+"/"+foreign+"/archive", command(map[string]any{"revision": 1}), 404, "NOT_FOUND")

	// The document stays when it is not sent and goes when it is sent empty.
	call(owner, root+"/"+lessor+"/update", command(map[string]any{"revision": 1, "kinds": []string{"LESSOR"}, "name": "Alfa Locações"}), 200, "")
	call(owner, root+"/"+lessor+"/update", command(map[string]any{"revision": 1, "kinds": []string{"LESSOR"}, "name": "Perdida"}), 409, "CONFLICT")
	if v := list(owner, map[string]any{"kind": "LESSOR"})[0].(map[string]any); v["document"] != "***.***.***-25" || v["contact"] != nil || v["name"] != "Alfa Locações" || v["revision"] != float64(2) {
		t.Fatal("edit", v)
	}
	call(owner, root+"/"+lessor+"/update", command(map[string]any{"revision": 2, "kinds": []string{"LESSOR"}, "name": "Alfa Locações", "document": ""}), 200, "")
	if v := list(owner, map[string]any{"kind": "LESSOR"})[0].(map[string]any); v["document"] != nil || v["document_kind"] != nil {
		t.Fatal("document not removed", v)
	}

	// AC5: a work order names a supplier in use, and keeps an archived one.
	order := map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Troca de óleo", "supplier_id": foreign}
	call(owner, base+"/maintenance/work-orders/save", command(order), 422, "VALIDATION_FAILED")
	order["supplier_id"] = id
	work := call(owner, base+"/maintenance/work-orders/save", command(order), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	call(owner, root+"/"+id+"/archive", command(map[string]any{"revision": 1}), 200, "")
	call(owner, root+"/"+id+"/archive", command(map[string]any{"revision": 2}), 409, "CONFLICT")
	call(owner, root+"/"+id+"/update", command(map[string]any{"revision": 2, "kinds": []string{"OTHER"}, "name": "X"}), 409, "CONFLICT")
	call(owner, base+"/maintenance/work-orders/save", command(order), 422, "VALIDATION_FAILED")
	call(owner, base+"/maintenance/work-orders/save", command(map[string]any{"action": "QUOTE", "work_order_id": work, "revision": 1, "selected_quote_cents": 1000}), 200, "")
	orders := call(finance, base+"/maintenance/work-orders/review/list", map[string]any{}, 200, "")["work_orders"].([]any)
	if len(orders) != 1 || orders[0].(map[string]any)["supplier_id"] != id {
		t.Fatal("the order does not name its supplier", orders)
	}
	var kept string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT supplier_id::text FROM org_work_orders WHERE id=$1`, work).Scan(&kept); err != nil || kept != id {
		t.Fatal("the order lost its archived supplier", kept, err)
	}
	if got := list(owner, map[string]any{"archived": true}); len(got) != 1 || got[0].(map[string]any)["archived_at"] == nil {
		t.Fatal("archived list")
	}
	if got := call(reader, root+"/names/list", map[string]any{}, 200, "")["items"].([]any); got[1].(map[string]any)["archived"] != true {
		t.Fatal("archived name not marked", got)
	}
	// The archived supplier freed its document.
	call(owner, root+"/create", command(map[string]any{"kinds": []string{"OTHER"}, "name": "Beta nova", "document": "12ABC34501DE35"}), 201, "")
	if catalog() != before {
		t.Fatal("the public catalog changed")
	}
	var leaked int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events a WHERE a.org_id=$1 AND a.target_type='supplier' AND to_jsonb(a)::text ~ '(52998224725|12ABC34501DE35|Balc|Alfa)'`, fx.scope.OrgID().String()).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatal("supplier data entered the audit", leaked, err)
	}
}

// Two people registering the same document leave one supplier, and archiving
// races an order that names the supplier without leaving a wrong choice.
func TestSuppliersSerializeTheirDocumentAndTheirChoice(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	finance := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, finance, "FINANCE", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	race := func(calls [2]func() int) [2]int {
		start, done := make(chan struct{}), make(chan [2]int, 2)
		for i, run := range calls {
			go func() { <-start; done <- [2]int{i, run()} }()
		}
		close(start)
		var out [2]int
		for range calls {
			got := <-done
			out[got[0]] = got[1]
		}
		return out
	}
	send := func(p matrixPerson, path string, body map[string]any) func() int {
		body["schema_version"], body["operation_id"] = 1, onboardingID(t)
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return func() int {
			r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+path, strings.NewReader(string(raw)))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", deviceTestOrigin)
			r.AddCookie(p.cookie)
			r.Header.Set("X-CSRF", p.csrf)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w.Code
		}
	}
	create := func(p matrixPerson) func() int {
		return send(p, "/fleet/suppliers/create", map[string]any{"kinds": []string{"WORKSHOP"}, "name": "Oficina", "document": "11222333000181"})
	}
	if got := race([2]func() int{create(owner), create(finance)}); got[0]+got[1] != 201+409 {
		t.Fatal("same document", got)
	}
	for range 5 {
		var id string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_suppliers WHERE archived_at IS NULL`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		got := race([2]func() int{
			send(finance, "/fleet/suppliers/"+id+"/archive", map[string]any{"revision": 1}),
			send(owner, "/maintenance/work-orders/save", map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Revisão", "supplier_id": id}),
		})
		if got[0] != 200 || got[1] != 200 && got[1] != 422 {
			t.Fatal("archive and choice", got)
		}
		var late int
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_work_orders w JOIN org_suppliers s ON(s.org_id,s.id)=(w.org_id,w.supplier_id) WHERE s.id=$1`, id).Scan(&late); err != nil || late != 0 != (got[1] == 200) {
			t.Fatal("the answer and the stored choice differ", got, late, err)
		}
		if code := create(owner)(); code != 201 {
			t.Fatal("freed document", code)
		}
	}
}

// supplierAdminExec proves the table's own rules: the owner of the schema is
// refused too.
func supplierAdminExec(t *testing.T, pool *pgxpool.Pool, org, statement string, args ...any) error {
	t.Helper()
	return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), statement, args...)
		return err
	})
}

func TestSupplierSchemaIsForcedRLSAndKeepsItsHistory(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	id := onboardingID(t)
	matrixCall(t, fx, router, owner, base+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": id, "kinds": []string{"PARTS"}, "name": "Peças"}, 201, "", "", nil)
	refused := func(name, code, statement string, args ...any) {
		t.Helper()
		err := supplierAdminExec(t, fx.f.Admin, fx.scope.OrgID().String(), statement, args...)
		if err == nil || !strings.Contains(err.Error(), "SQLSTATE "+code) {
			t.Fatal(name, err)
		}
	}
	refused("delete", "55000", `DELETE FROM org_suppliers WHERE id=$1`, id)
	// A tenure may name a supplier (000342), so only a cascade reaches the guard.
	refused("truncate", "0A000", `TRUNCATE org_suppliers`)
	refused("truncate cascade", "55000", `TRUNCATE org_suppliers CASCADE`)
	refused("stale revision", "55000", `UPDATE org_suppliers SET name='X' WHERE id=$1`, id)
	refused("author", "55000", `UPDATE org_suppliers SET revision=2,created_at=created_at-interval '1 day' WHERE id=$1`, id)
	refused("unknown kind", "23514", `UPDATE org_suppliers SET revision=2,kinds='{BANK}' WHERE id=$1`, id)
	refused("document without kind", "23514", `UPDATE org_suppliers SET revision=2,document='11222333000181' WHERE id=$1`, id)
	refused("station of parts", "23514", `UPDATE org_suppliers SET revision=2,station_id=id WHERE id=$1`, id)
	refused("no audit", "23503", `INSERT INTO org_suppliers(org_id,id,kinds,name,created_by) SELECT org_id,gen_random_uuid(),'{OTHER}','X',created_by FROM org_suppliers WHERE id=$1`, id)
	var forced bool
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_suppliers'::regclass`).Scan(&forced); err != nil || !forced {
		t.Fatal("row security", forced, err)
	}
	var seen int
	if err := fx.f.Runtime.QueryRow(t.Context(), `SELECT count(*) FROM org_suppliers`).Scan(&seen); err != nil || seen != 0 {
		t.Fatal("suppliers outside an organization", seen, err)
	}
}

const supplierMigration = "000341_organization_suppliers.sql"

// Populated previous head → 340: a failed attempt leaves nothing, the next one
// recovers, the previous image stays compatible, and a record that already
// carried an identifier with no supplier behind it can still be worked on.
func TestSupplierPopulatedUpgradeIsAdditiveAndRecoverable(t *testing.T) {
	version := strings.SplitN(supplierMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > supplierMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != supplierMigration {
			previous[entry.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	fx := legalFixtureFor(t, f, onboarding, actor, flags)
	if _, _, err := fx.onboarding.Repository.ActivateOrganization(t.Context(), fx.scope, fx.actor, fx.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	org, order := fx.scope.OrgID().String(), onboardingID(t)
	var unit string
	if err := f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_units WHERE org_id=$1`, org).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	asset, _ := lifecycleAssetIn(t, fx, reservationStore(t, fx), unit, fleet.Active)
	insert := `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,origin_kind,supplier_id,description,state,requester_membership_id) VALUES($1,$2,$3,$4,'CORRECTIVE','MANUAL',$5,'Legado','REQUESTED',$6)`
	exec := func(statement string, args ...any) error {
		return supplierAdminExec(t, f.Admin, org, statement, args...)
	}
	if err := exec(insert, org, order, onboardingID(t), asset, onboardingID(t), fx.member); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_agg(to_jsonb(x))::text FROM org_work_orders x`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	broken := fstest.MapFS{}
	for name, file := range current {
		broken[name] = file
	}
	broken[supplierMigration] = &fstest.MapFile{Data: append(append([]byte{}, current[supplierMigration].Data...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_suppliers') IS NULL AND NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='org_supplier_choice') AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&clean); err != nil || !clean {
		t.Fatal("failed migration left something behind", clean, err)
	}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatal("recovery", applied, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous image", err)
	}
	if snapshot() != before {
		t.Fatal("the migration rewrote stored records")
	}
	if err := exec(`UPDATE org_work_orders SET state='QUOTED',selected_quote_cents=1,revision=revision+1 WHERE id=$1`, order); err != nil {
		t.Fatal("an existing record stopped", err)
	}
	if err := exec(insert, org, onboardingID(t), onboardingID(t), asset, nil, fx.member); err != nil {
		t.Fatal("a record with no supplier", err)
	}
	if err := exec(insert, org, onboardingID(t), onboardingID(t), asset, onboardingID(t), fx.member); err == nil || !strings.Contains(err.Error(), "SQLSTATE 23514") {
		t.Fatal("an unknown supplier was accepted", err)
	}
}
