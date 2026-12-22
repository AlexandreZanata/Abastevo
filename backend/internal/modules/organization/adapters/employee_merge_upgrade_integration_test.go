//go:build integration

package adapters_test

import (
	"context"
	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	memberpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
	"io/fs"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestEmployeeMergeOrdinaryPopulatedUpgradeRollbackRecovery(t *testing.T) {
	const name = "000193_employee_merge.sql"
	previous := fstest.MapFS{}
	entries, e := fs.ReadDir(migrations.Files, ".")
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.Name() != "schema_min_supported" && entry.Name() >= name {
			continue
		}
		raw, e := fs.ReadFile(migrations.Files, entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	old := legalFixtureFor(t, f, onboarding, actor, flags)
	grantEmployeeTables(t, old)
	catalog, e := audit.NewCatalog(memberpg.InvitationAuditDefinitions())
	if e != nil {
		t.Fatal(e)
	}
	invfx := invitationFixtureState{legalFixtureState: old, invites: &memberpg.InvitationStore{Pool: f.Runtime, Memberships: old.store.Memberships, Authority: &orgpg.InvitationAuthority{Memberships: old.store.Memberships, Roles: old.store.Roles, Capabilities: flags, Settings: &orgpg.SettingsStore{Pool: f.Runtime}}, Audit: auditpg.NewStore(f.Runtime, catalog)}}
	fx := membershipAccessOn(t, invfx)
	source, survivor := mergeEmployee(t, fx, "Synthetic upgrade source"), mergeEmployee(t, fx, "Synthetic upgrade survivor")
	snapshot := func() string {
		t.Helper()
		var out string
		if e := f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(x)ORDER BY org_id,id)FROM org_employee_identities x),(SELECT jsonb_agg(to_jsonb(x)ORDER BY org_id,employee_id)FROM org_employee_profiles x),(SELECT jsonb_agg(to_jsonb(x)ORDER BY org_id,id)FROM org_memberships x),(SELECT jsonb_agg(to_jsonb(x)ORDER BY org_id,id)FROM org_role_assignments x),(SELECT jsonb_agg(to_jsonb(x)ORDER BY org_id,operation_id)FROM org_audit_events x))::text`).Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	before := snapshot()
	migrator := f.RuntimeRole + "_access_migrator"
	role := pgx.Identifier{migrator}.Sanitize()
	if _, e := f.Admin.Exec(t.Context(), "CREATE ROLE "+role+" NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;GRANT USAGE,CREATE ON SCHEMA public TO "+role+";GRANT SELECT,INSERT ON schema_migrations TO "+role+";GRANT REFERENCES ON accounts,org_employee_identities,org_audit_events TO "+role); e != nil {
		t.Fatal(e)
	}
	// The ordinary migration role owns the existing table/function it must extend.
	if _, e := f.Admin.Exec(t.Context(), "ALTER TABLE org_employee_identities OWNER TO "+role+";ALTER FUNCTION org_employee_identity_guard() OWNER TO "+role); e != nil {
		t.Fatal(e)
	}
	var guardBefore string
	if e := f.Admin.QueryRow(t.Context(), `SELECT pg_get_functiondef('org_employee_identity_guard()'::regprocedure)`).Scan(&guardBefore); e != nil {
		t.Fatal(e)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, e := f.Admin.Exec(ctx, "REASSIGN OWNED BY "+role+" TO CURRENT_USER;DROP OWNED BY "+role+";DROP ROLE "+role); e != nil {
			t.Error(e)
		}
	})
	location, e := url.Parse(f.AdminDSN)
	if e != nil {
		t.Fatal(e)
	}
	params := location.Query()
	params.Set("options", "-c role="+migrator)
	location.RawQuery = strings.ReplaceAll(params.Encode(), "+", "%20")
	raw, e := fs.ReadFile(migrations.Files, name)
	if e != nil {
		t.Fatal(e)
	}
	broken := fstest.MapFS{name: &fstest.MapFile{Data: append(append([]byte(nil), raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, e := migratetest.Apply(t.Context(), location.String(), broken); e == nil || !strings.Contains(e.Error(), "SQLSTATE 22012") {
		t.Fatal("injected migration failure not reached", e)
	}
	var clean bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_employee_merge_commands') IS NULL AND to_regclass('org_employee_merged_pointer') IS NULL AND to_regprocedure('org_employee_merge_command_guard()') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000193')`).Scan(&clean); e != nil || !clean || snapshot() != before {
		t.Fatal("partial failed upgrade", e)
	}
	var guardAfter string
	if e := f.Admin.QueryRow(t.Context(), `SELECT pg_get_functiondef('org_employee_identity_guard()'::regprocedure)`).Scan(&guardAfter); e != nil || guardAfter != guardBefore {
		t.Fatal("failed upgrade changed guard", e)
	}

	current := fstest.MapFS{}
	for key, value := range previous {
		current[key] = value
	}
	current[name] = &fstest.MapFile{Data: raw}
	if applied, e := migratetest.Apply(t.Context(), location.String(), current); e != nil || len(applied) != 1 || applied[0] != "000193" {
		t.Fatal("upgrade recovery", applied, e)
	}
	if snapshot() != before {
		t.Fatal("historical source rewritten")
	}
	if applied, e := migratetest.Apply(t.Context(), location.String(), current); e != nil || len(applied) != 0 {
		t.Fatal("repeat upgrade", e)
	}
	if e := migrate.Check(t.Context(), f.Admin, previous); e != nil {
		t.Fatal("previous image compatibility", e)
	}
	invitationCount(t, fx.invitationFixtureState, `SELECT count(*) FROM org_employee_merge_commands`, 0)
	s := employeeMergeStore(t, fx)
	c := mergeCommand(t, fx, mergePreview(t, fx, s, source, survivor))
	if _, e := mergeWrite(t, fx, s, c); e != nil {
		t.Fatal(e)
	}
	tx, e := f.Admin.Begin(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if _, e := tx.Exec(t.Context(), "SET LOCAL ROLE "+role); e != nil {
		t.Fatal(e)
	}
	var n int
	if e := tx.QueryRow(t.Context(), `SELECT count(*) FROM org_employee_merge_commands`).Scan(&n); e != nil || n != 0 {
		t.Fatal("owner bypassed RLS", e)
	}
	_ = tx.Rollback(t.Context())
	if _, e := f.Admin.Exec(t.Context(), "GRANT UPDATE,DELETE,TRUNCATE ON org_employee_merge_commands TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"org_employee_merge_commands"} {
		teamSQLCode(t, unitSchemaExec(t, old, "DELETE FROM "+table), "55000")
		teamSQLCode(t, unitSchemaExec(t, old, "UPDATE "+table+" SET operation_id=operation_id"), "55000")
	}
	teamSQLCode(t, unitSchemaExec(t, old, `TRUNCATE org_employee_merge_commands`), "55000")
}
