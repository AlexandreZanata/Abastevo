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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

// migrationsBefore is the released chain up to, but excluding, one migration.
func migrationsBefore(t *testing.T, migration string) fstest.MapFS {
	t.Helper()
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
	return previous
}

// migratorRole applies one migration as a role with only these grants.
func migratorRole(t *testing.T, f *orgtest.Fixture, suffix, grants string) string {
	t.Helper()
	name := f.RuntimeRole + suffix
	role := pgx.Identifier{name}.Sanitize()
	if _, err := f.Admin.Exec(t.Context(), "CREATE ROLE "+role+" NOLOGIN NOSUPERUSER NOBYPASSRLS; "+strings.ReplaceAll(grants, "$role", role)); err != nil {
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
	options.Set("options", "-c role="+name)
	location.RawQuery = strings.ReplaceAll(options.Encode(), "+", "%20")
	return location.String()
}

// JRN-13. The migration only adds objects: a forced failure after its last
// statement leaves the previous image, and the retry indexes the statement
// lines confirmed before it without changing them.
func TestSupportUpgradeRollsBackAndRecoversOverConfirmedStatements(t *testing.T) {
	const migration = "000314_organization_import_support.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	scan := func(query string, out any) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, query).Scan(out); err != nil {
			t.Fatal(err)
		}
	}
	// A statement confirmed under the previous image. Its organization graph is
	// irrelevant here, so the disposable row bypasses the foreign keys.
	const statement = `SELECT md5(COALESCE(string_agg(to_jsonb(l)::text,','),'')) FROM org_card_statement_lines l`
	tx, err := f.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SET LOCAL session_replication_role = replica`, `INSERT INTO org_card_statement_lines(org_id,connection_id,provider_code,source_account_id,
  transaction_hash,fact_hash,occurred_at,occurred_submicro,paid_centavos,confirmed_by,operation_id)
  SELECT org_id,gen_random_uuid(),'synthetic-card',gen_random_uuid(),repeat('a',64),repeat('b',64),clock_timestamp(),0,97350,gen_random_uuid(),gen_random_uuid()
  FROM organizations LIMIT 1`} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var lines, kept string
	scan(statement, &lines)
	const facts = `SELECT md5(COALESCE((SELECT string_agg(relname||relrowsecurity::text||relforcerowsecurity::text,',' ORDER BY relname)
  FROM pg_class WHERE relnamespace='public'::regnamespace AND relkind IN ('r','v','i') AND relname NOT IN
  ('org_support_operator_grants','org_support_events','org_support_operator_grants_pkey','org_support_events_pkey','org_card_statement_batch',
   'org_support_events_latest','org_support_operator_grants_org_id_admin_session_id_key','org_support_events_org_id_operation_id_key')),''))`
	var before, after string
	scan(facts, &before)
	dsn := migratorRole(t, f, "_support", `GRANT USAGE,CREATE ON SCHEMA public TO $role;
 GRANT SELECT,INSERT ON schema_migrations TO $role;
 GRANT REFERENCES ON organizations,admin_sessions,staff_assignments,org_audit_events TO $role;
 ALTER TABLE org_card_statement_lines OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var ok bool
	scan(`SELECT NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version='000314')
  AND to_regclass('org_support_operator_grants') IS NULL AND to_regclass('org_support_events') IS NULL
  AND to_regclass('org_card_statement_batch') IS NULL
  AND to_regprocedure('org_support_transition()') IS NULL AND to_regprocedure('org_support_binding_guard()') IS NULL`, &ok)
	if !ok {
		t.Fatal("failed migration left support objects behind")
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000314" {
		t.Fatalf("migration recovery failed: %v %v", applied, err)
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 0 {
		t.Fatal("migration rerun", applied, err)
	}
	// The previous image keeps serving during and after the rollout.
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal(err)
	}
	scan(facts, &after)
	scan(statement, &kept)
	if before != after || lines != kept || lines == "d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatal("upgrade changed an existing relation, its row security or a confirmed line")
	}
	scan(`SELECT count(*)=2 AND bool_and(relrowsecurity AND relforcerowsecurity) FROM pg_class
  WHERE oid IN ('org_support_operator_grants'::regclass,'org_support_events'::regclass)`, &ok)
	if !ok {
		t.Fatal("support tables without forced row security")
	}
	scan(`SELECT NOT has_table_privilege('public','org_support_operator_grants','SELECT') AND NOT has_table_privilege('public','org_support_events','SELECT')`, &ok)
	if !ok {
		t.Fatal("support tables readable by PUBLIC")
	}
}
