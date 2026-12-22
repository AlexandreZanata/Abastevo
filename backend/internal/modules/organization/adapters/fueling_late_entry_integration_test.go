//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// fuelingRightsSince moves the start of every right in the test company, so an
// old fueling is not held for a permission that did not exist yet.
func fuelingRightsSince(t *testing.T, f *orgtest.Fixture, org string, ago time.Duration) {
	t.Helper()
	statements := []string{`SELECT set_config('anpfuel.org_id','` + org + `',true)`}
	for _, right := range [][3]string{{"org_memberships", "(created_at,started_at)", "started_at IS NOT NULL"}, {"org_role_assignments", "(created_at,valid_from)", "true"}, {"org_asset_assignments", "(recorded_at,valid_from)", "true"}} {
		statements = append(statements, `ALTER TABLE `+right[0]+` DISABLE TRIGGER USER`,
			fmt.Sprintf(`UPDATE %s SET %s=(SELECT v,v FROM (SELECT clock_timestamp()-make_interval(secs=>%d) AS v) s) WHERE org_id='%s' AND %s`, right[0], right[1], int64(ago.Seconds()), org, right[2]),
			`ALTER TABLE `+right[0]+` ENABLE TRIGGER USER`)
	}
	tx, err := f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	for _, statement := range statements {
		if _, err := tx.Exec(t.Context(), statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// BR-FUEL-022, B-BR-EMP-743: a fueling received long after it happened keeps
// its instant and carries a warning that the reviewer must answer.
func TestLateFuelingKeepsItsInstantAndAsksForANote(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx, d := x.deviceFixtureState, x.syncFixtureState
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{48}, 32), Pool: fx.f.Runtime, Accounts: fx.accounts}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	signed := meterIntakeHTTPFixture{syncFixtureState: d, server: server, path: base + "/sync/operations"}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	post := func(path string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+path, body, status, code, "", nil)
	}
	total := 100
	purchase := func(ago time.Duration, change func(p map[string]any), want ...string) string {
		t.Helper()
		total++
		at := x.declaredNow(t).Add(-ago)
		op := x.op(t, d, at, func(e, p map[string]any) {
			missing("Synthetic paper note")(e, p)
			p["quantity"], p["paid_total"], p["unit_price"], p["unit_price_text"] = strconv.Itoa(total*1000), strconv.Itoa(total), nil, nil
			if change != nil {
				change(p)
			}
		})
		if ack := signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("purchase refused", ack.Result(), ack.Code())
		}
		id := op.Snapshot().Entity.ID
		view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, "")
		got := []string{}
		for _, code := range view["warnings"].([]any) {
			got = append(got, code.(string))
		}
		if !slices.Equal(got, want) {
			t.Fatal("late warning", ago, got, want)
		}
		var kept bool
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT occurred_at=$3::timestamptz FROM org_fuelings WHERE org_id=$1 AND id=$2`, org, id, at.Truncate(time.Microsecond)).Scan(&kept); err != nil || !kept {
			t.Fatal("the declared instant changed", err)
		}
		return id
	}
	const day = 24 * time.Hour
	fuelingRightsSince(t, fx.f, org, 60*day)
	purchase(7*day-time.Hour, nil)
	late := purchase(7*day+time.Hour, nil, "LATE_ENTRY")
	// Every warning of one fueling is kept.
	purchase(8*day, func(p map[string]any) {
		p["quantity"], p["unit_price"], p["unit_price_text"], p["paid_total"] = "900000", "6490", "6,490", "1"
	}, "ARITHMETIC_MISMATCH", "LATE_ENTRY", "OVER_CAPACITY")

	decide := func(kind string, sequence int, notes map[string]any, status int, code string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind, "reason": ""}
		if notes != nil {
			body["warning_notes"] = notes
		}
		post("/fuelings/"+late+"/review/decide", body, status, code)
	}
	decide("OPEN", 1, nil, 200, "")
	decide("APPROVE", 2, nil, 422, "VALIDATION_FAILED")
	decide("APPROVE", 2, map[string]any{"LATE_ENTRY": "Synthetic note found in the cab"}, 200, "")

	// The limit in force at receipt decides, for the next fueling only.
	limits := func(days int) {
		t.Helper()
		if _, err := fx.f.Admin.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,false)`, org); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.f.Admin.Exec(t.Context(), `INSERT INTO org_finding_settings(org_id,late_entry_days) VALUES($1,$2) ON CONFLICT(org_id) DO UPDATE SET late_entry_days=$2`, org, days); err != nil {
			t.Fatal(err)
		}
	}
	limits(30)
	purchase(29*day, nil)
	limits(0)
	purchase(time.Hour, nil, "LATE_ENTRY")
	var stored int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_fueling_warnings WHERE org_id=$1 AND code='LATE_ENTRY'`, org).Scan(&stored); err != nil || stored != 3 {
		t.Fatal("a later limit changed an earlier fueling", stored, err)
	}
}

// Fuelings stored before this release gain no warning, a failed upgrade
// changes nothing, and the previous image accepts the new head.
func TestLateFuelingUpgradeLeavesEarlierFuelingsUnchanged(t *testing.T) {
	const migration = "000347_organization_fueling_late_entry.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	d := x.syncFixtureState
	purchase := func(warnings int) string {
		t.Helper()
		op := x.op(t, d, x.declaredNow(t).Add(-8*24*time.Hour), func(e, p map[string]any) {
			missing("Synthetic paper note")(e, p)
			p["unit_price"], p["unit_price_text"] = nil, nil
		})
		ack, err := x.process(t, d, op)
		x.accepted(t, op, ack, err, warnings, 0)
		return op.Snapshot().Entity.ID
	}
	fuelingRightsSince(t, f, x.scope.OrgID().String(), 60*24*time.Hour)
	purchase(0)

	dsn := migratorRole(t, f, "_late", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;ALTER TABLE org_fuelings OWNER TO $role;ALTER TABLE org_fueling_warnings OWNER TO $role;ALTER TABLE org_finding_settings OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var proved bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000347') AND to_regprocedure('org_fueling_late_warning()') IS NULL
 AND NOT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='org_finding_settings'::regclass AND attname='late_entry_days')`).Scan(&proved); err != nil || !proved {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000347" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	fuelingGrants(t, x.legalFixtureState)
	later := purchase(1)
	if err := f.Admin.QueryRow(ctx, `SELECT array_agg(fueling_id::text)=ARRAY[$1::text] FROM org_fueling_warnings WHERE code='LATE_ENTRY'`, later).Scan(&proved); err != nil || !proved {
		t.Fatal("upgrade rewrote an earlier fueling or missed the next one", err)
	}
}
