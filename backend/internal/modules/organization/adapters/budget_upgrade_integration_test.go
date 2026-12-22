//go:build integration

package adapters_test

import (
	"context"
	"io/fs"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

func TestBudgetUpgradePreservesSignedReceiptAndRecovers(t *testing.T) {
	checkBudgetUpgrade(t, "000311_organization_budget_lines.sql")
}

func TestBudgetUsageUpgradePreservesSignedReceiptAndRecovers(t *testing.T) {
	checkBudgetUpgrade(t, "000313_organization_budget_usage.sql")
}

func checkBudgetUpgrade(t *testing.T, migration string) {
	t.Helper()
	version, _, _ := strings.Cut(migration, "_")
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() != "schema_min_supported" && (e.Name() >= migration || !strings.HasSuffix(e.Name(), ".sql")) {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous[e.Name()] = &fstest.MapFile{Data: data}
	}
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), nil)
	accepted, err := x.processDirect(t, x.syncFixtureState, op)
	if err != nil || accepted.Result() != protocol.Accepted {
		t.Fatalf("prior image did not create the signed expense: %v", err)
	}
	migrator := f.RuntimeRole + "_budget_migrator"
	role := pgx.Identifier{migrator}.Sanitize()
	setup := "CREATE ROLE " + role + " NOLOGIN NOSUPERUSER NOBYPASSRLS; GRANT USAGE,CREATE ON SCHEMA public TO " + role +
		"; GRANT SELECT,INSERT ON schema_migrations TO " + role
	if version == "000311" {
		setup += "; GRANT REFERENCES ON org_audit_events,org_expenses,org_memberships,organizations,org_units,org_cost_centres,org_assets,org_employee_identities TO " + role +
			"; GRANT TRIGGER,SELECT ON org_expense_review_entries,org_fueling_review_entries TO " + role + "; GRANT SELECT ON org_expenses,org_fuelings TO " + role
	} else {
		setup += "; ALTER FUNCTION org_unit_current_usage(uuid,uuid) OWNER TO " + role + "; ALTER FUNCTION org_cost_centre_current_usage(uuid,uuid) OWNER TO " + role +
			"; ALTER FUNCTION org_asset_current_usage(uuid,uuid) OWNER TO " + role + "; ALTER FUNCTION org_budget_line_origin() OWNER TO " + role
	}
	if _, err := f.Admin.Exec(ctx, setup); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := f.Admin.Exec(ctx, "REASSIGN OWNED BY "+role+" TO CURRENT_USER; DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error(err)
		}
	})
	location, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	options := location.Query()
	options.Set("options", "-c role="+migrator)
	location.RawQuery = strings.ReplaceAll(options.Encode(), "+", "%20")
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	definitions := func() string {
		t.Helper()
		var result string
		if err := f.Admin.QueryRow(ctx, `SELECT string_agg(pg_get_functiondef(oid),E'\n' ORDER BY proname)
 FROM pg_proc WHERE pronamespace='public'::regnamespace AND proname IN
 ('org_budget_line_origin','org_asset_current_usage','org_unit_current_usage','org_cost_centre_current_usage')`).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := definitions()
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, location.String(), broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var untouched bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)
 AND ($1<>'000311' OR (to_regclass('org_budget_lines') IS NULL AND to_regclass('org_budget_facts') IS NULL
 AND to_regprocedure('org_budget_guard_approval()') IS NULL))`, version).Scan(&untouched); err != nil || !untouched || definitions() != before {
		t.Fatalf("failed migration changed the prior image: %v", err)
	}
	current := fstest.MapFS{}
	for name, file := range previous {
		current[name] = file
	}
	current[migration] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(ctx, location.String(), current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatalf("populated migration recovery failed: %v %v", applied, err)
	}
	replay, err := x.processDirect(t, x.syncFixtureState, op)
	if err != nil || string(replay.CanonicalBytes()) != string(accepted.CanonicalBytes()) {
		t.Fatalf("upgrade changed the retained receipt: %v", err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal(err)
	}
	if applied, err := migratetest.Apply(ctx, location.String(), current); err != nil || len(applied) != 0 {
		t.Fatal("migration rerun", err)
	}
	var intact bool
	if err := f.Admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM org_expenses WHERE origin_kind='DIRECT' AND review_state='SUBMITTED' AND revision=1)=1
 AND NOT EXISTS(SELECT 1 FROM org_expense_review_entries) AND NOT EXISTS(SELECT 1 FROM org_budget_lines)
 AND (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_budget_lines'::regclass)`).Scan(&intact); err != nil || !intact {
		t.Fatal("upgrade changed expense, history or RLS", err)
	}
	if version == "000313" {
		// Protect structure, actor and employee references in the new sources.
		var guarded bool
		if err := f.Admin.QueryRow(ctx, `SELECT count(*)=6 FROM pg_constraint c
 WHERE c.contype='f' AND c.convalidated AND cardinality(c.conkey)=2 AND cardinality(c.confkey)=2
 AND (c.conrelid,c.confrelid,c.conname) IN (
 ('org_budget_lines'::regclass,'org_units'::regclass,'org_budget_lines_org_id_unit_id_fkey'),
 ('org_budget_lines'::regclass,'org_cost_centres'::regclass,'org_budget_lines_org_id_cost_centre_id_fkey'),
 ('org_budget_lines'::regclass,'org_assets'::regclass,'org_budget_lines_org_id_asset_id_fkey'),
 ('org_budget_lines'::regclass,'org_memberships'::regclass,'org_budget_lines_org_id_actor_membership_id_fkey'),
 ('org_budget_lines'::regclass,'org_employee_identities'::regclass,'org_budget_lines_org_id_employee_id_fkey'),
 ('org_trip_orphan_costs'::regclass,'org_assets'::regclass,'org_trip_orphan_costs_org_id_asset_id_fkey'))`).Scan(&guarded); err != nil || !guarded {
			t.Fatal("scoped structural or person references lost", err)
		}
		f.GrantFleetUsage(t)
		if err := database.WithOrgTx(ctx, f.Runtime, x.scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT org_asset_current_usage($1,$2) IS NOT NULL
 AND (org_unit_current_usage($1,$3)->>'budgets')::bigint=0`, x.scope.OrgID().String(), x.vehicle.AssetID, x.unit).Scan(&guarded)
		}); err != nil || !guarded {
			t.Fatal("usage unavailable after migration recovery", err)
		}
	}
}
