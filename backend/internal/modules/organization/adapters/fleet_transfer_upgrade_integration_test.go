//go:build integration

package adapters_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

const transferMigration = "000339_organization_asset_transfers.sql"

// Populated previous head → 339: a failed attempt changes nothing, the next
// one recovers, no stored asset or period is rewritten, the previous image
// stays compatible and an asset that already existed can be transferred.
func TestFleetTransferPopulatedUpgradeIsAdditiveAndRecoverable(t *testing.T) {
	version := strings.SplitN(transferMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > transferMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != transferMigration {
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
	s := reservationStore(t, fx)
	var unit string
	if err := f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_units WHERE org_id=$1`, org).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	active, _ := lifecycleAssetIn(t, fx, s, unit, fleet.Active)
	draft, _ := lifecycleAssetIn(t, fx, s, unit, fleet.Draft)
	disposed, _ := lifecycleAssetIn(t, fx, s, unit, fleet.Disposed)
	if _, err := f.Admin.Exec(t.Context(), `DROP FUNCTION org_asset_unit_at(uuid,uuid,timestamptz)`); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array(
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_assets x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,valid_from) FROM org_asset_unit_periods x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,asset_id,valid_from) FROM org_asset_cost_centre_periods x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_audit_events x))::text`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	broken := fstest.MapFS{}
	for name, file := range current {
		broken[name] = file
	}
	broken[transferMigration] = &fstest.MapFile{Data: append(append([]byte{}, current[transferMigration].Data...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_asset_transfers') IS NULL AND to_regprocedure('org_asset_unit_at(uuid,uuid,timestamptz)') IS NULL
 AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)
 AND EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='org_asset_unit_periods_immutable' AND tgtype&8=8)`, version).Scan(&clean); err != nil || !clean || snapshot() != before {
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
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_asset_transfers TO "+role+";GRANT UPDATE,DELETE ON org_asset_unit_periods,org_asset_cost_centre_periods TO "+role); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{active, draft, disposed} {
		if got := transferUnitNow(t, fx, s, asset); got != unit {
			t.Fatal("existing asset lost its unit", got)
		}
	}
	sul := allocationUnit(t, fx, "SUL")
	at := lifecycleDBNow(t, fx).Truncate(time.Microsecond)
	if _, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: active, UnitID: sul, EffectiveAt: &at}); err != nil {
		t.Fatal("transfer of an existing asset", err)
	}
	if got := transferUnitNow(t, fx, s, active); got != sul {
		t.Fatal("transfer after the upgrade", got)
	}
}
