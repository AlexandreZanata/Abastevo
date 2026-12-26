//go:build integration

package adapters_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/go-chi/chi/v5"
)

// driverLicenceControl turns the existing maintenance control on or off.
func driverLicenceControl(t *testing.T, fx deviceFixtureState, router chi.Router, owner matrixPerson, on bool) {
	t.Helper()
	matrixCall(t, fx, router, owner, "/v1/orgs/"+fx.scope.OrgID().String()+"/maintenance/plans/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLIANCE_TOGGLE_LICENCE", "licence_enabled": on}, 200, "", "", nil)
}

func driverProfileCommand(t *testing.T, revision int, expiry string, categories ...string) map[string]any {
	t.Helper()
	if categories == nil {
		categories = []string{}
	}
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "licence_categories": categories, "licence_expiry_day": expiry, "expected_revision": revision}
}

// BUC-EMP-370 through the composed company entry with the runtime role of the
// release: the control, the facts, the derived answer, the removal and the
// refusals.
func TestDriverProfileThroughComposedCompanyHTTP(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	person := func(role string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, p, role, map[bool]string{true: "SELF", false: "ORG"}[role == "DRIVER"], "ACTIVE")
		return p
	}
	auditor, reader, driver := person("AUDITOR"), person("APPROVER"), person("DRIVER")
	root := base + "/employees/" + driver.employee + "/driver-profile"
	call := func(p matrixPerson, path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, p, path, body, status, code, "", nil)
	}
	read := func(p matrixPerson) map[string]any {
		t.Helper()
		return call(p, root+"/read", map[string]any{}, 200, "")
	}
	command := func(revision int, expiry string, categories ...string) map[string]any {
		return driverProfileCommand(t, revision, expiry, categories...)
	}

	// Off by default: nothing is accepted and nothing reads as eligible.
	if v := read(owner); v["control_enabled"] != false || v["recorded"] != false || v["eligibility"] != "NOT_INFORMED" || v["revision"] != float64(0) || v["licence_expiry_day"] != "" || len(v["licence_categories"].([]any)) != 0 {
		t.Fatal("before the control", v)
	}
	call(owner, root+"/change", command(0, "2099-12-31", "B"), 409, "CONTROL_DISABLED")
	driverLicenceControl(t, fx, router, owner, true)
	if v := read(owner); v["control_enabled"] != true || v["eligibility"] != "NOT_INFORMED" {
		t.Fatal("control on", v)
	}

	for name, body := range map[string]map[string]any{
		"unknown category":  command(0, "2099-12-31", "F"),
		"repeated category": command(0, "2099-12-31", "B", "B"),
		"unreal day":        command(0, "2099-02-30", "B"),
		"nothing to remove": command(0, ""),
	} {
		t.Run(name, func(t *testing.T) {
			matrixCall(t, fx, router, owner, root+"/change", body, 422, "VALIDATION_FAILED", "", nil)
		})
	}
	for _, field := range []string{"licence_categories", "licence_expiry_day", "expected_revision"} {
		missing := command(0, "2099-12-31", "B")
		delete(missing, field)
		call(owner, root+"/change", missing, 422, "VALIDATION_FAILED")
	}
	for _, field := range []string{"licence_number", "photo", "eligibility", "blocks_trip"} {
		extra := command(0, "2099-12-31", "B")
		extra[field] = "x"
		call(owner, root+"/change", extra, 400, "MALFORMED")
	}

	first := command(0, "2099-12-31", "D", "B")
	if v := call(owner, root+"/change", first, 200, ""); v["replayed"] != false || v["eligibility"] != "ELIGIBLE" || v["employee_id"] != driver.employee {
		t.Fatal("not saved", v)
	}
	if v := call(owner, root+"/change", first, 200, ""); v["replayed"] != true || v["eligibility"] != "ELIGIBLE" {
		t.Fatal("no replay", v)
	}
	if v := read(reader); v["recorded"] != true || v["revision"] != float64(1) || v["eligibility"] != "ELIGIBLE" || v["licence_expiry_day"] != "2099-12-31" || !reflect.DeepEqual(v["licence_categories"], []any{"B", "D"}) {
		t.Fatal("stored facts", v)
	}
	first["licence_expiry_day"] = "2098-12-31"
	call(owner, root+"/change", first, 409, "OPERATION_ID_REUSED")
	call(owner, root+"/change", command(0, "2098-12-31", "B"), 409, "CONFLICT")

	// A day that has passed is saved and answered at once; a missing fact is
	// never eligible.
	if v := call(owner, root+"/change", command(1, "2020-01-31", "B"), 200, ""); v["eligibility"] != "EXPIRED" {
		t.Fatal("expired", v)
	}
	if v := read(owner); v["eligibility"] != "EXPIRED" || v["revision"] != float64(2) {
		t.Fatal("expired read", v)
	}
	for i, c := range []struct {
		expiry     string
		categories []string
	}{{"", []string{"B"}}, {"2099-12-31", nil}} {
		if v := call(owner, root+"/change", command(2+i, c.expiry, c.categories...), 200, ""); v["eligibility"] != "NOT_INFORMED" {
			t.Fatal("a missing fact", v)
		}
		if v := read(owner); v["eligibility"] != "NOT_INFORMED" || v["recorded"] != true {
			t.Fatal("a missing fact, read", v)
		}
	}

	// The control off withholds the facts, says that something is stored and
	// still lets it be removed.
	call(owner, root+"/change", command(4, "2099-12-31", "B"), 200, "")
	driverLicenceControl(t, fx, router, owner, false)
	if v := read(owner); v["control_enabled"] != false || v["recorded"] != true || v["eligibility"] != "NOT_INFORMED" || v["licence_expiry_day"] != "" || len(v["licence_categories"].([]any)) != 0 {
		t.Fatal("facts shown while off", v)
	}
	call(owner, root+"/change", command(5, "2099-12-31", "C"), 409, "CONTROL_DISABLED")
	removal := command(5, "")
	if v := call(owner, root+"/change", removal, 200, ""); v["eligibility"] != "NOT_INFORMED" || v["replayed"] != false {
		t.Fatal("removal", v)
	}
	if v := call(owner, root+"/change", removal, 200, ""); v["replayed"] != true {
		t.Fatal("removal replay", v)
	}
	driverLicenceControl(t, fx, router, owner, true)
	if v := read(owner); v["recorded"] != false || v["revision"] != float64(6) || v["eligibility"] != "NOT_INFORMED" {
		t.Fatal("something survived the removal", v)
	}

	// Who may, and whose.
	matrixCall(t, fx, router, reader, root+"/change", command(6, "2099-12-31", "B"), 403, "FORBIDDEN", "idn.employee.manage", nil)
	matrixCall(t, fx, router, auditor, root+"/change", command(6, "2099-12-31", "B"), 403, "FORBIDDEN", "idn.employee.manage", nil)
	matrixCall(t, fx, router, auditor, root+"/read", map[string]any{}, 403, "FORBIDDEN", "idn.employee.read", nil)
	matrixCall(t, fx, router, driver, root+"/change", command(6, "2099-12-31", "B"), 403, "FORBIDDEN", "idn.employee.manage", nil)
	matrixCall(t, fx, router, driver, root+"/read", map[string]any{}, 403, "FORBIDDEN", "idn.employee.read", nil)
	for _, path := range []string{"/change", "/read"} {
		body := map[string]any{}
		if path == "/change" {
			body = command(0, "2099-12-31", "B")
		}
		call(owner, base+"/employees/"+onboardingID(t)+"/driver-profile"+path, body, 404, "NOT_FOUND")
		call(owner, "/v1/orgs/"+onboardingID(t)+"/employees/"+driver.employee+"/driver-profile"+path, body, 404, "NOT_FOUND")
	}

	// It gates nothing: the expired driver keeps the access they had.
	call(owner, root+"/change", command(6, "2020-01-31", "B"), 200, "")
	call(driver, base+"/fleet/assignments/mine/list", map[string]any{}, 200, "")

	// After the employee left, the facts can only be removed.
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, driver.member); err != nil {
		t.Fatal(err)
	}
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2`, org, driver.member); err != nil {
		t.Fatal(err)
	}
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_employee_identities SET state='TERMINATED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, driver.employee); err != nil {
		t.Fatal(err)
	}
	call(owner, root+"/change", command(7, "2099-12-31", "B"), 409, "CONFLICT")
	call(owner, root+"/change", command(7, ""), 200, "")

	var changed, removed, leaked, kept int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE a.action='idn.driver_profile.changed'),count(*) FILTER(WHERE a.action='idn.driver_profile.removed'),
 count(*) FILTER(WHERE to_jsonb(a)::text ~ '(2099-12-31|2020-01-31|ELIGIBLE|EXPIRED|licence)') FROM org_audit_events a WHERE a.org_id=$1 AND a.target_id=$2 AND a.action LIKE 'idn.driver_profile.%'`, org, driver.employee).Scan(&changed, &removed, &leaked); err != nil || changed != 6 || removed != 2 || leaked != 0 {
		t.Fatal("audit", changed, removed, leaked, err)
	}
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_driver_profiles WHERE org_id=$1 AND(licence_categories<>'{}' OR licence_expiry_day IS NOT NULL)`, org).Scan(&kept); err != nil || kept != 0 {
		t.Fatal("licence facts kept after the removal", kept, err)
	}
}

// B-BR-EMP-692: the day is the one at the home unit. These two zones never
// share a calendar day, so one expiry is over in one and valid in the other.
func TestDriverEligibilityUsesTheHomeUnitDay(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	driverLicenceControl(t, fx, router, owner, true)
	var organizationZone string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT time_zone FROM organizations WHERE org_id=$1`, org).Scan(&organizationZone); err != nil {
		t.Fatal(err)
	}
	employee := func(name, zone string) string {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "display_name": name, "registration_number": name}
		if zone != "" {
			unit := onboardingID(t)
			if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_units(org_id,id,name,code,time_zone,state) VALUES($1,$2,$3,$3,$4,'ACTIVE')`, org, unit, name, zone); err != nil {
				t.Fatal(err)
			}
			body["home_unit_id"] = unit
		}
		return matrixCall(t, fx, router, owner, base+"/employees/create", body, 201, "", "", nil)["employee_id"].(string)
	}
	ahead, behind, unplaced := employee("AHEAD", "Pacific/Kiritimati"), employee("BEHIND", "Pacific/Pago_Pago"), employee("NOUNIT", "")
	profile := func(id string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+"/employees/"+id+"/driver-profile/read", map[string]any{}, 200, "", "", nil)
	}
	last := profile(behind)["evaluated_day"].(string)
	for _, id := range []string{ahead, behind} {
		matrixCall(t, fx, router, owner, base+"/employees/"+id+"/driver-profile/change", driverProfileCommand(t, 0, last, "B"), 200, "", "", nil)
	}
	west, east := profile(behind), profile(ahead)
	if west["evaluated_day"] != last {
		t.Skip("the local day turned while the test ran")
	}
	if west["eligibility"] != "ELIGIBLE" || west["time_zone"] != "Pacific/Pago_Pago" || east["eligibility"] != "EXPIRED" || east["time_zone"] != "Pacific/Kiritimati" || east["evaluated_day"].(string) <= last {
		t.Fatal("local day", west, east)
	}
	if v := profile(unplaced); v["time_zone"] != organizationZone || v["eligibility"] != "NOT_INFORMED" {
		t.Fatal("without a home unit", v, organizationZone)
	}

	// The profile has the reach of the employee record, which a grant over one
	// unit does not open.
	supervisor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, supervisor, "SUPERVISOR", "UNIT", "ACTIVE")
	for _, path := range []string{"/read", "/driver-profile/read"} {
		matrixCall(t, fx, router, supervisor, base+"/employees/"+ahead+path, map[string]any{}, 403, "FORBIDDEN", "idn.employee.read", nil)
	}
}

// B-BR-EMP-693: two people who saw the same profile leave one change, and the
// other one is told.
func TestDriverProfileConcurrentChangesKeepOne(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	driverLicenceControl(t, fx, router, owner, true)
	other := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, other, "ADMIN", "ORG", "ACTIVE")
	target := matrixNewPerson(t, fx, router)
	path := "/v1/orgs/" + fx.scope.OrgID().String() + "/employees/" + target.employee + "/driver-profile/change"
	send := func(p matrixPerson, revision int, category string) func() int {
		raw, err := json.Marshal(driverProfileCommand(t, revision, "2099-12-31", category))
		if err != nil {
			t.Fatal(err)
		}
		return func() int {
			r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path, strings.NewReader(string(raw)))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", deviceTestOrigin)
			r.AddCookie(p.cookie)
			r.Header.Set("X-CSRF", p.csrf)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w.Code
		}
	}
	for revision := range 6 { // The first round races for the first row.
		one, two := send(owner, revision, "B"), send(other, revision, "C")
		codes := make(chan int, 2)
		go func() { codes <- one() }()
		go func() { codes <- two() }()
		if a, b := <-codes, <-codes; a+b != 200+409 {
			t.Fatal("concurrent changes", revision, a, b)
		}
	}
	var revision, events int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT revision,(SELECT count(*) FROM org_audit_events a WHERE a.org_id=p.org_id AND a.action='idn.driver_profile.changed') FROM org_driver_profiles p WHERE employee_id=$1`, target.employee).Scan(&revision, &events); err != nil || revision != 6 || events != 6 {
		t.Fatal("history", revision, events, err)
	}
}

// B-BR-EMP-691: a company in a pilot can neither turn the control on nor send
// a licence fact.
func TestDriverProfilePilotStoresNoLicenceFact(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	tx, err := fx.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role='replica'"); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(t.Context(), `UPDATE org_onboarding_commands SET terms_kind='PILOT',terms_version=$1,terms_digest=$2 WHERE kind='CREATED' AND org_id=$3`, d.PilotTermsVersion, d.PilotTermsDigest, org); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("pilot fixture", err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	root := "/v1/orgs/" + org + "/employees/" + owner.employee + "/driver-profile"
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/maintenance/plans/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLIANCE_TOGGLE_LICENCE", "licence_enabled": true}, 400, "MALFORMED", "", nil)
	for _, body := range []map[string]any{driverProfileCommand(t, 0, "", "B"), driverProfileCommand(t, 0, "2099-12-31")} {
		matrixCall(t, fx, router, owner, root+"/change", body, 400, "MALFORMED", "", nil)
	}
	if v := matrixCall(t, fx, router, owner, root+"/read", map[string]any{}, 200, "", "", nil); v["data_mode"] != "PILOT" || v["control_enabled"] != false || v["eligibility"] != "NOT_INFORMED" {
		t.Fatal("pilot read", v)
	}
	var rows int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_driver_profiles`).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("a pilot stored licence facts", rows, err)
	}
}

const driverProfileMigration = "000344_organization_driver_profiles.sql"

// Populated previous head → 343: a failed attempt leaves nothing, the next one
// recovers and writes no stored employee, the previous image stays compatible,
// and the table keeps its own rules against the owner of the schema.
func TestDriverProfilePopulatedUpgradeAndSchemaRules(t *testing.T) {
	version := strings.SplitN(driverProfileMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > driverProfileMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != driverProfileMigration {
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
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM org_employee_identities x),(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.employee_id) FROM org_employee_profiles x),(SELECT jsonb_agg(to_jsonb(x) ORDER BY x.operation_id) FROM org_audit_events x))::text`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	broken := fstest.MapFS{}
	for name, file := range current {
		broken[name] = file
	}
	broken[driverProfileMigration] = &fstest.MapFile{Data: append(append([]byte{}, current[driverProfileMigration].Data...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_driver_profiles') IS NULL AND to_regproc('org_driver_profile_guard') IS NULL AND to_regproc('org_driver_licence_control') IS NULL AND to_regproc('org_driver_categories_valid') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&clean); err != nil || !clean {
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

	exec := func(statement string, args ...any) error {
		return supplierAdminExec(t, f.Admin, org, statement, args...)
	}
	refused := func(name, code, statement string, args ...any) {
		t.Helper()
		if err := exec(statement, args...); err == nil || !strings.Contains(err.Error(), "SQLSTATE "+code) {
			t.Fatal(name, err)
		}
	}
	// Audit rows are borrowed from the setup; each one names its operation.
	var events []string
	if err := f.Admin.QueryRow(t.Context(), `SELECT array_agg(operation_id::text ORDER BY operation_id) FROM org_audit_events WHERE org_id=$1`, org).Scan(&events); err != nil || len(events) < 2 {
		t.Fatal("audit fixture", len(events), err)
	}
	var employee string
	if err := f.Admin.QueryRow(t.Context(), `SELECT employee_id::text FROM org_memberships WHERE org_id=$1 AND id=$2`, org, fx.member).Scan(&employee); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO org_driver_profiles(org_id,employee_id,licence_categories,licence_expiry_day,revision,operation_id) VALUES($1,$2,$3,$4,$5,$6)`
	day := time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)
	refused("control off", "55000", insert, org, employee, []string{"B"}, day, 1, events[0])
	if err := exec(`INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,hold_active,state,reason,actor_membership_id) VALUES($1,$1,$2,'POLICY','DRIVER_LICENCE_CONTROL',true,'ENABLED','synthetic',$3)`, org, onboardingID(t), fx.member); err != nil {
		t.Fatal(err)
	}
	refused("no audit", "23503", insert, org, employee, []string{"B"}, day, 1, onboardingID(t))
	refused("unknown employee", "23503", insert, org, onboardingID(t), []string{"B"}, day, 1, events[0])
	refused("another organization", "42501", insert, onboardingID(t), employee, []string{"B"}, day, 1, events[0])
	refused("no fact", "23514", insert, org, employee, []string{}, nil, 1, events[0])
	refused("unknown category", "23514", insert, org, employee, []string{"F"}, day, 1, events[0])
	refused("unordered categories", "23514", insert, org, employee, []string{"D", "B"}, day, 1, events[0])
	refused("repeated category", "23514", insert, org, employee, []string{"B", "B"}, day, 1, events[0])
	refused("endless day", "23514", `INSERT INTO org_driver_profiles(org_id,employee_id,licence_categories,licence_expiry_day,revision,operation_id) VALUES($1,$2,'{B}','infinity',1,$3)`, org, employee, events[0])
	refused("starts later", "23514", insert, org, employee, []string{"B"}, day, 2, events[0])
	if err := exec(insert, org, employee, []string{"A", "ACC", "B", "C", "D", "E"}, day, 1, events[0]); err != nil {
		t.Fatal(err)
	}
	refused("same operation", "23514", `UPDATE org_driver_profiles SET revision=2`)
	refused("skipped revision", "23514", `UPDATE org_driver_profiles SET revision=3,operation_id=$1`, events[1])
	refused("deleted", "55000", `DELETE FROM org_driver_profiles`)
	refused("truncated", "55000", `TRUNCATE org_driver_profiles`)
	if err := exec(`UPDATE org_driver_profiles SET revision=2,operation_id=$1,licence_categories='{}',licence_expiry_day=NULL`, events[1]); err != nil {
		t.Fatal("removal", err)
	}
	var forced bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_driver_profiles'::regclass`).Scan(&forced); err != nil || !forced {
		t.Fatal("row security", forced, err)
	}
}
