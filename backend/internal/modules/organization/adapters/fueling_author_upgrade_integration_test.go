//go:build integration

package adapters_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func TestFuelingAuthorUpgradePreservesSignedReceiptAndRecovers(t *testing.T) {
	const migration = "000315_organization_fueling_author.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), nil)
	accepted, err := x.process(t, x.syncFixtureState, op)
	if err != nil || accepted.Result() != protocol.Accepted {
		t.Fatalf("prior image did not create the signed fueling: %v", err)
	}
	dsn := migratorRole(t, f, "_fuel_author", `GRANT USAGE,CREATE ON SCHEMA public TO $role;
 GRANT SELECT,INSERT ON schema_migrations TO $role; GRANT REFERENCES ON org_sync_review_items TO $role;
 GRANT SELECT ON org_budget_lines,org_expenses,org_fuelings,org_expense_review_entries TO $role;
 ALTER TABLE org_fueling_review_entries OWNER TO $role; ALTER VIEW org_budget_facts OWNER TO $role;
 ALTER FUNCTION org_fueling_review_decision_source() OWNER TO $role;
 ALTER FUNCTION org_fueling_duplicate_pending(uuid,uuid) OWNER TO $role;
 ALTER FUNCTION org_card_statement_proof() OWNER TO $role;
 ALTER FUNCTION org_sync_review_source_valid(uuid,uuid,text,bigint) OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var untouched bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version='000315')
 AND to_regclass('org_fueling_change_holds') IS NULL
 AND to_regprocedure('org_sync_review_source_through_314(uuid,uuid,text,bigint)') IS NULL
 AND to_regprocedure('org_fueling_warning_codes(uuid,uuid,bigint)') IS NULL
 AND NOT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='org_fueling_review_entries'::regclass AND attname='corrected_quantity')
 AND pg_get_viewdef('org_budget_facts'::regclass) NOT LIKE '%corrected_paid_centavos%'`).Scan(&untouched); err != nil || !untouched {
		t.Fatalf("failed migration changed the prior image: %v", err)
	}
	current := fstest.MapFS{}
	for name, file := range previous {
		current[name] = file
	}
	current[migration] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000315" {
		t.Fatalf("populated migration recovery failed: %v %v", applied, err)
	}
	replay, err := x.process(t, x.syncFixtureState, op)
	if err != nil || string(replay.CanonicalBytes()) != string(accepted.CanonicalBytes()) {
		t.Fatalf("upgrade changed the retained receipt: %v", err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal(err)
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 0 {
		t.Fatal("migration rerun", err)
	}
	var intact bool
	if err := f.Admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM org_expenses WHERE origin_kind='FUELING' AND review_state='SUBMITTED' AND revision=1)=1
 AND (SELECT count(*) FROM org_fueling_review_entries WHERE kind='SUBMIT' AND corrected_quantity IS NULL AND revision=1)=1
 AND NOT EXISTS(SELECT 1 FROM org_fueling_change_holds)
 AND (SELECT count(*)=2 FROM pg_class WHERE relname IN ('org_fueling_review_entries','org_fueling_change_holds') AND relrowsecurity AND relforcerowsecurity)`).Scan(&intact); err != nil || !intact {
		t.Fatal("upgrade changed expense, history or RLS", err)
	}
}
