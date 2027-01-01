//go:build integration

package adapters_test

import (
	"io/fs"
	"maps"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// A failed upgrade must leave the previous policy intact. Both that policy
// and one written later by the previous image get the four-hour default.
func TestStationaryGuardUpgradeRecoveryAndLegacyPolicyWrite(t *testing.T) {
	const filename = "000772_tracking_stationary_guard.sql"
	ctx := t.Context()
	previous := migrationsBefore(t, filename)
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	legal := legalFixtureFor(t, f, onboarding, actor, flags)
	x := trackingFixtureOn(t, tripFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legal)))))
	x.inForce(t)
	org := x.scope.OrgID().String()
	raw, err := fs.ReadFile(migrations.Files, filename)
	if err != nil {
		t.Fatal(err)
	}
	current := maps.Clone(previous)
	current[filename] = &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(ctx, f.AdminDSN, current); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatal("did not reach injected failure", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000772')
 AND NOT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='org_tracking_policies'::regclass AND attname='stationary_hours' AND NOT attisdropped)
 AND EXISTS (SELECT 1 FROM org_tracking_policies WHERE org_id=$1 AND revision=1 AND policy='EXPECTED')`, org).Scan(&clean); err != nil || !clean {
		t.Fatal("partial change after failed guard upgrade", err)
	}
	current[filename] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(ctx, f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != "000772" {
		t.Fatal("upgrade", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("previous schema check", err)
	}
	x.inForce(t) // INSERT with exactly the original five columns.
	if applied, err := migratetest.Apply(ctx, f.AdminDSN, current); err != nil || len(applied) != 0 {
		t.Fatal("upgrade replay", applied, err)
	}
	var count int
	if err := f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_tracking_policies WHERE org_id=$1 AND revision IN(1,2) AND policy='EXPECTED' AND stationary_hours=4`, org).Scan(&count); err != nil || count != 2 {
		t.Fatal("previous policy or legacy write differs", count, err)
	}
}
