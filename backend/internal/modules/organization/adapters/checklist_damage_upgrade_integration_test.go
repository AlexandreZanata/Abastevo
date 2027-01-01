//go:build integration

package adapters_test

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const damageMigration = "000801_checklist_run_damages.sql"

// BR-CHECK-009 upgrade rehearsal: populated pre-000801 database -> injected
// failure rolls back cleanly -> recovery applies once -> replay is a no-op ->
// new checklist run generates atomic non-blocking DAMAGE rows.
func TestChecklistDamagePopulatedUpgradeFailureRecoveryAndReplay(t *testing.T) {
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() >= damageMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	f := orgtest.NewWithMigrations(t, previous)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = ctx
	})
	raw, err := fs.ReadFile(migrations.Files, damageMigration)
	if err != nil {
		t.Fatal(err)
	}
	version := strings.SplitN(damageMigration, "_", 2)[0]
	broken := fstest.MapFS{damageMigration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatal("injected damage migration failure not reached", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `
SELECT NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='org_incident_reports' AND column_name='checklist_run_id')
 AND NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='org_checklist_run_answers' AND column_name='damage_id')
 AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&clean); err != nil || !clean {
		t.Fatal("failed 000801 migration altered schema", clean, err)
	}
	current := fstest.MapFS{}
	for k, v := range previous {
		current[k] = v
	}
	current[damageMigration] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatal("000801 recovery apply", applied, err)
	}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 0 {
		t.Fatal("000801 replay not idempotent", applied, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous schema compatibility check failed", err)
	}
	// Smoke check: new checklist run creates linked damage row atomically.
	f.GrantAuthorityRead(t)
	f.GrantFleetUsage(t)
	x0 := tripStateOn(t, f)
	tripGrants(t, x0.legalFixtureState)
	x0.assets.ChecklistBlocks = checklistBlockSource(t, x0.legalFixtureState)
	e := incidentFixtureOn(t, eventFixtureOn(t, x0))
	tripReviewGrants(t, e.f)
	x := runFixtureOn(t, handlingState{incidentState: e})
	d := x.syncFixtureState
	template := x.template(t, checklist.Departure, organizationTarget())
	at := x.declaredNow(t)
	op := x.runOp(t, d, x.runPayload(template.TemplateID, 1, 1, at.Add(-time.Minute), "BLOCKING", answer("OK", nil), answer("NOT_OK", "Synthetic upgrade issue"), answer("OK", nil)), at, nil)
	ack, err := x.process(t, d, op)
	x.runAccepted(t, op, ack, err, 3)
	var damages int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_incident_reports WHERE org_id=$1 AND checklist_run_id=$2 AND report_type='DAMAGE' AND NOT blocks_use`, x.scope.OrgID().String(), runOf(op)).Scan(&damages); err != nil || damages != 1 {
		t.Fatal("upgraded schema did not record checklist damage", damages, err)
	}
}
