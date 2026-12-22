//go:build integration

package adapters_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// Fuelings stored before this release keep no limit and gain no warning. A
// failed upgrade changes nothing, and the same application code then stores
// the warning of the next fueling.
func TestFuelingCapacityUpgradeLeavesEarlierFuelingsUnchanged(t *testing.T) {
	const migration = "000317_organization_fueling_capacity.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	d := x.syncFixtureState
	purchase := func(warnings int) string {
		t.Helper()
		op := x.op(t, d, x.declaredNow(t), func(e, p map[string]any) {
			missing("Synthetic dark panel")(e, p)
			p["quantity"], p["unit_price"], p["unit_price_text"] = "900000", nil, nil
		})
		ack, err := x.process(t, d, op)
		x.accepted(t, op, ack, err, warnings, 0)
		return op.Snapshot().Entity.ID
	}
	earlier := purchase(0)

	dsn := migratorRole(t, f, "_capacity", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;ALTER TABLE org_fuelings OWNER TO $role;ALTER TABLE org_fueling_warnings OWNER TO $role;ALTER FUNCTION org_fueling_warning_codes(uuid,uuid,bigint) OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var proved bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000317') AND to_regprocedure('org_fueling_tank_limit()') IS NULL
 AND NOT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='org_fuelings'::regclass AND attname='tank_limit')`).Scan(&proved); err != nil || !proved {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000317" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	fuelingGrants(t, x.legalFixtureState)
	later := purchase(1)
	if err := f.Admin.QueryRow(ctx, `SELECT (SELECT tank_limit IS NULL FROM org_fuelings WHERE id=$1) AND (SELECT tank_limit=210000 FROM org_fuelings WHERE id=$2)
 AND (SELECT array_agg(fueling_id::text) FROM org_fueling_warnings WHERE code='OVER_CAPACITY')=ARRAY[$2::text]`, earlier, later).Scan(&proved); err != nil || !proved {
		t.Fatal("upgrade rewrote an earlier fueling or missed the next one", err)
	}
}
