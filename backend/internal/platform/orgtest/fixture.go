//go:build integration

// Package orgtest provides disposable PostGIS and two synthetic organizations
// for private enterprise adapter tests. It requires an explicit test DSN.
package orgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/runtimegrants"
)

// Organization contains the shared scope and deliberately colliding record keys.
type Organization struct {
	Key      string `json:"key"`
	ID       string `json:"id"`
	ParentID string `json:"parent_id"`
	RecordID string `json:"record_id"`
	Number   string `json:"number"`
}

// Scope returns this fixture organization's validated scope.
func (org Organization) Scope(t *testing.T) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(org.ID)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// Fixture owns a fresh migrated database and a separate ordinary runtime login.
// AdminDSN is only for rehearsing migrations against this disposable database.
type Fixture struct {
	AdminDSN      string
	Admin         *pgxpool.Pool
	Runtime       *pgxpool.Pool
	RuntimeRole   string        // Target of explicit fixture grants, not necessarily the runtime login.
	Maintenance   *pgxpool.Pool // Ordinary fixture role for direct schema probes only.
	Organizations []Organization
	runtimeConfig *pgxpool.Config
}

// New creates and cleans up only its own uniquely named database and login.
// The supplied DSN must permit CREATE DATABASE/ROLE on disposable PostGIS.
func New(t *testing.T) *Fixture {
	t.Helper()
	return NewWithMigrations(t, dbmigrations.Files)
}

// NewWithMigrations rehearses an upgrade from a caller-supplied previous chain.
func NewWithMigrations(t *testing.T, files fs.FS) *Fixture {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("orgtest requires an explicit disposable ANPFUEL_TEST_DATABASE_URL")
	}
	location, err := url.Parse(dsn)
	if err != nil || (location.Scheme != "postgres" && location.Scheme != "postgresql") {
		t.Fatal("orgtest requires a PostgreSQL URL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	control, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("orgtest cannot connect to disposable PostGIS")
	}
	suffix := randomHex(t, 8)
	databaseName := "emp_isolation_" + suffix
	f := &Fixture{RuntimeRole: "emp_runtime_" + suffix}
	t.Cleanup(func() {
		if f.Admin != nil {
			f.Admin.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		defer control.Close(cleanupCtx)
		if _, err := control.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{databaseName}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("orgtest database cleanup failed: %v", err)
		}
		if _, err := control.Exec(cleanupCtx, "DROP ROLE IF EXISTS "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Errorf("orgtest role cleanup failed: %v", err)
		}
	})
	if _, err := control.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{databaseName}.Sanitize()); err != nil {
		t.Fatalf("orgtest create database: %v", err)
	}
	password := randomHex(t, 24)
	// Both interpolated values are generated here. The identifier is quoted
	// and the password alphabet is restricted to hexadecimal.
	if _, err := control.Exec(ctx, "CREATE ROLE "+pgx.Identifier{f.RuntimeRole}.Sanitize()+
		" LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '"+password+"'"); err != nil {
		t.Fatal("orgtest create runtime login failed")
	}
	location.Path = "/" + databaseName
	f.AdminDSN = location.String()
	if _, err := migratetest.Apply(ctx, f.AdminDSN, files); err != nil {
		t.Fatalf("orgtest migrate fresh database: %v", err)
	}
	f.Admin, err = pgxpool.New(ctx, f.AdminDSN)
	if err != nil {
		t.Fatal("orgtest open migration pool failed")
	}
	// The upgrade tests write through today's stores on an earlier schema.
	// Before 000339 an asset never left its activation unit, so the function
	// those stores read is stated here with that meaning; 000339 replaces it.
	if _, err := f.Admin.Exec(ctx, `DO $$ BEGIN
 IF to_regclass('public.org_assets') IS NOT NULL AND to_regprocedure('public.org_asset_unit_at(uuid,uuid,timestamptz)') IS NULL THEN
  CREATE FUNCTION public.org_asset_unit_at(selected_org UUID,selected_asset UUID,instant TIMESTAMPTZ) RETURNS UUID LANGUAGE sql STABLE SET search_path=pg_catalog AS
   'SELECT unit_id FROM public.org_assets WHERE org_id=selected_org AND id=selected_asset';
 END IF;
END $$`); err != nil {
		t.Fatalf("orgtest earlier schema: %v", err)
	}
	var postgis string
	if err := f.Admin.QueryRow(ctx, "SELECT PostGIS_version()").Scan(&postgis); err != nil || postgis == "" {
		t.Fatal("orgtest requires actual PostGIS")
	}
	t.Logf("PostGIS %s", postgis)
	f.runtimeConfig, err = pgxpool.ParseConfig(f.AdminDSN)
	if err != nil {
		t.Fatal("orgtest parse runtime config failed")
	}
	f.runtimeConfig.ConnConfig.User = f.RuntimeRole
	f.runtimeConfig.ConnConfig.Password = password
	f.runtimeConfig.MinConns = 0
	if os.Getenv("ANPFUEL_TEST_RUNTIME_GRANTS") == "script" && files == dbmigrations.Files {
		// Script mode (EDR-365): the runtime pools log in as a role provisioned
		// only by infra/db/runtime-role.sql. Grants that tests address to
		// RuntimeRole land on the separate fixture login, so a passing test
		// proves the reviewed inventory alone serves the composition.
		f.Maintenance = f.RuntimePool(t, 1)
		role, secret := f.ProvisionScriptRole(t)
		// The release gives a new table no privilege at all. The tables of the
		// product exist by now; what comes later is an example of the test.
		if _, err := f.Admin.Exec(ctx, "ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		f.runtimeConfig.ConnConfig.User, f.runtimeConfig.ConnConfig.Password = role, secret
		t.Logf("orgtest runtime pools use the script-provisioned role")
	}
	f.Runtime = f.RuntimePool(t, 1)
	if f.Maintenance == nil {
		f.Maintenance = f.Runtime
	}
	// Installed device projections run in every existing membership-ending
	// transaction. The ordinary fixture role needs the exact source effect
	// privileges even when the selected membership has no enrolled device.
	var devices bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('public.org_device_enrollments') IS NOT NULL`).Scan(&devices); err != nil {
		t.Fatal(err)
	}
	if devices {
		if _, err := f.Admin.Exec(ctx, "GRANT SELECT,UPDATE ON org_device_enrollments TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}

	var closure bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('public.org_closure_requests') IS NOT NULL`).Scan(&closure); err != nil {
		t.Fatal(err)
	}
	if closure {
		if _, err := f.Admin.Exec(ctx, "GRANT SELECT ON org_closure_requests TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}

	f.GrantAuthorityRead(t)
	f.GrantFleetUsage(t)
	f.GrantMeterUsage(t)
	f.GrantAssignmentReductions(t)
	f.GrantReservationReductions(t)

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("orgtest repository location unavailable")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../contracts/testdata/enterprise/fixture-two-orgs-v1.json"))
	if err != nil {
		t.Fatalf("orgtest read shared organizations: %v", err)
	}
	var data struct {
		Version       int            `json:"schema_version"`
		Organizations []Organization `json:"organizations"`
	}
	if err := json.Unmarshal(raw, &data); err != nil || data.Version != 1 || len(data.Organizations) != 2 {
		t.Fatal("orgtest requires the version 1 two-organization fixture")
	}
	f.Organizations = data.Organizations
	var roots bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('public.organizations') IS NOT NULL`).Scan(&roots); err != nil {
		t.Fatal(err)
	}
	for _, org := range f.Organizations {
		org.Scope(t)
		if roots {
			// Only an ownership identity for synthetic foundation fixtures, not
			// invented organization metadata, memberships or activation.
			if _, err := f.Admin.Exec(ctx, `INSERT INTO organizations(org_id) VALUES($1) ON CONFLICT DO NOTHING`, org.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	return f
}

// ProvisionScriptRole creates one more login in this disposable database,
// provisioned only by the reviewed runtime script applied as the migration
// owner, and returns its name and generated test secret. The role and its
// privileges are removed before the database cleanup.
func (f *Fixture) ProvisionScriptRole(t *testing.T) (string, string) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("orgtest repository location unavailable")
	}
	script, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../..", runtimegrants.ScriptPath))
	if err != nil {
		t.Fatalf("orgtest read runtime script: %v", err)
	}
	role := "emp_script_" + randomHex(t, 8)
	sql, err := runtimegrants.ForRole(script, role)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		name := pgx.Identifier{role}.Sanitize()
		if _, err := f.Admin.Exec(ctx, "DROP OWNED BY "+name+"; DROP ROLE IF EXISTS "+name); err != nil {
			t.Errorf("orgtest script role cleanup failed: %v", err)
		}
	})
	if _, err := f.Admin.Exec(t.Context(), sql); err != nil {
		t.Fatalf("orgtest apply runtime script: %v", err)
	}
	secret := randomHex(t, 24)
	// Generated hexadecimal test secret for a quoted generated identifier.
	if _, err := f.Admin.Exec(t.Context(), "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" PASSWORD '"+secret+"'"); err != nil {
		t.Fatal("orgtest set script role secret failed")
	}
	// Bound unexpected waits so a failed concurrency assertion cannot hang cleanup.
	if _, err := f.Admin.Exec(t.Context(), "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" SET lock_timeout='120s'; ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" SET idle_in_transaction_session_timeout='120s'"); err != nil {
		t.Fatal(err)
	}
	return role, secret
}

// ScriptRuntimePool opens a bounded pool logged in as a script-provisioned role.
func (f *Fixture) ScriptRuntimePool(t *testing.T, role, secret string, maxConns int32) *pgxpool.Pool {
	t.Helper()
	config := f.runtimeConfig.Copy()
	config.ConnConfig.User, config.ConnConfig.Password = role, secret
	config.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal("orgtest open script runtime pool failed")
	}
	t.Cleanup(pool.Close)
	return pool
}

// RuntimeLogin identifies the sessions to observe in pg_stat_activity or
// target when simulating lost access. Never address fixture grants to it.
func (f *Fixture) RuntimeLogin() string {
	return f.runtimeConfig.ConnConfig.User
}

// RuntimePrivilegeRole returns the quoted login for a REVOKE/restore pair.
// A fault-injection test must never grant a right the login did not already
// have. Check the table-level right before revoking it, including in script mode.
func (f *Fixture) RuntimePrivilegeRole(t *testing.T, table, privilege string) string {
	t.Helper()
	login := f.RuntimeLogin()
	var allowed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT has_table_privilege($1::name, $2::text, $3::text)`, login, pgx.Identifier{"public", table}.Sanitize(), privilege).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if !allowed {
		t.Fatalf("cannot simulate losing %s on %s: runtime does not hold the privilege", privilege, table)
	}
	return pgx.Identifier{login}.Sanitize()
}

// GuardExec runs a negative schema probe with the exact fixture grants
// needed to reach its trigger. The caller still checks the original error,
// including its SQLSTATE, constraint or message. These commands are outside
// the runtime inventory: the script login must lack the privilege (42501).
// Test commands the script grants directly against Runtime instead.
func (f *Fixture) GuardExec(t *testing.T, scope kernel.OrgScope, sql string, args ...any) error {
	t.Helper()
	probe := func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	}
	err := database.WithOrgTx(t.Context(), f.Maintenance, scope, probe)
	if f.RuntimeLogin() != f.RuntimeRole {
		var guard, rejection *pgconn.PgError
		if !errors.As(err, &guard) {
			t.Fatal("maintenance probe did not reach a database refusal")
		}
		actual := database.WithOrgTx(t.Context(), f.Runtime, scope, probe)
		if !errors.As(actual, &rejection) || rejection.Code != "42501" {
			t.Fatal("expected runtime access denial (42501), got", actual)
		}
	}
	return err
}

// RuntimePool opens an additional runtime pool with a bounded size.
func (f *Fixture) RuntimePool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()
	config := f.runtimeConfig.Copy()
	config.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal("orgtest open ordinary runtime pool failed")
	}
	t.Cleanup(pool.Close)
	return pool
}

func randomHex(t *testing.T, size int) string {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal("orgtest random identifier unavailable")
	}
	return hex.EncodeToString(data)
}

// GrantAuthorityRead lets the ordinary login read received delegations, which
// every authority read joins since 000346. The upgrade tests run today's
// authority on an earlier schema, where nobody had delegated: an empty table
// in a later schema of this login's path says that, and 000346 takes its
// place because public comes first. Such a test calls this again after the rest
// of the chain, as the migration command does with the grants of a release.
func (f *Fixture) GrantAuthorityRead(t *testing.T) {
	t.Helper()
	var roles, installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_role_assignments') IS NOT NULL,to_regclass('public.org_delegations') IS NOT NULL`).Scan(&roles, &installed); err != nil {
		t.Fatal(err)
	}
	r := pgx.Identifier{f.RuntimeRole}.Sanitize()
	switch {
	case installed:
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT ON org_delegations TO "+r); err != nil {
			t.Fatal(err)
		}
	case roles:
		if _, err := f.Admin.Exec(t.Context(), `CREATE SCHEMA orgtest_earlier;
CREATE TABLE orgtest_earlier.org_delegations(org_id UUID,id UUID,source_assignment_id UUID,delegator_membership_id UUID,delegate_membership_id UUID,
 role TEXT,scope_type TEXT,scope_target UUID,valid_from TIMESTAMPTZ,valid_to TIMESTAMPTZ,reason TEXT,ended_at TIMESTAMPTZ);
GRANT USAGE ON SCHEMA orgtest_earlier TO `+r+`;GRANT SELECT ON orgtest_earlier.org_delegations TO `+r+`;
ALTER ROLE `+r+` SET search_path=public,orgtest_earlier`); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantTeamReductions provisions only this disposable runtime role's current
// employee/membership reduction projection. Previous-chain rehearsals keep
// their original grants when the owning migration has not been installed.
func (f *Fixture) GrantTeamReductions(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_team_links') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,UPDATE ON org_teams,org_team_links TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantSettingsLifecycle enables only this fixture's atomic onboarding and
// designation-reduction projections; previous migration chains stay unchanged.
func (f *Fixture) GrantSettingsLifecycle(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_settings_versions') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		r := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_settings_versions,org_settings_designations,org_settings_notices TO "+r+"; GRANT SELECT,INSERT,UPDATE ON org_settings_heads TO "+r); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantOwnershipLifecycle enables only this disposable runtime's ownership
// receipts and reduction projections when their additive tables exist. Prior-chain upgrade
// fixtures keep their original grants; this is not runtime provisioning.
func (f *Fixture) GrantOwnershipLifecycle(t *testing.T) {
	t.Helper()
	f.GrantInvitationLifecycle(t)
	var transfers, notices, commands bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_ownership_transfers') IS NOT NULL,to_regclass('public.org_ownership_notices') IS NOT NULL,to_regclass('public.org_ownership_commands') IS NOT NULL`).Scan(&transfers, &notices, &commands); e != nil {
		t.Fatal(e)
	}
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if transfers {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,UPDATE ON org_ownership_transfers TO "+role); e != nil {
			t.Fatal(e)
		}
	}
	if notices {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_ownership_notices TO "+role); e != nil {
			t.Fatal(e)
		}
	}
	if commands {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_ownership_commands TO "+role); e != nil {
			t.Fatal(e)
		}
	}
}

// GrantInvitationLifecycle is limited to this disposable fixture runtime. It
// preserves previous-chain upgrade fixtures and is not production provisioning.
func (f *Fixture) GrantInvitationLifecycle(t *testing.T) {
	t.Helper()
	var installed bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_invitations') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_invitations TO "+role+";GRANT SELECT,INSERT ON org_invitation_commands,org_invitation_notices TO "+role); e != nil {
			t.Fatal(e)
		}
	}
	var redemption bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_invitation_acceptances') IS NOT NULL`).Scan(&redemption); e != nil {
		t.Fatal(e)
	}
	if redemption {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_invitation_locators,org_invitation_person_commands,org_invitation_acceptance_notices TO "+role+";GRANT SELECT,INSERT,UPDATE ON org_invitation_acceptances TO "+role); e != nil {
			t.Fatal(e)
		}
	}

}

// GrantMembershipAccessCommands enables only this disposable runtime's new
// manual lifecycle receipts/notices, never production role provisioning.
func (f *Fixture) GrantMembershipAccessCommands(t *testing.T) {
	t.Helper()
	var installed bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_membership_access_commands') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_membership_access_commands,org_membership_access_notices TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
			t.Fatal(e)
		}
	}
}

// GrantOffboardingCommands is disposable test provisioning, never runtime grants.
func (f *Fixture) GrantOffboardingCommands(t *testing.T) {
	t.Helper()
	var installed bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_offboarding_commands') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_offboarding_commands,org_offboarding_notices TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
			t.Fatal(e)
		}
	}
	// EMP-TRIP-018: the open-work source and the offboarding guard read the
	// trips in progress of the ending membership.
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_trips') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,id,author_membership_id,state) ON org_trips TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
			t.Fatal(e)
		}
	}
	// BR-IDN-028: the other work of the person, of each module that has some.
	f.grantRead(t, "org_asset_assignments", "org_delegations", "org_fuelings", "org_fueling_review_entries", "org_expenses", "org_expense_review_entries", "org_trip_review_entries")
}

// grantRead skips a table that the embedded migrations do not have yet.
func (f *Fixture) grantRead(t *testing.T, tables ...string) {
	t.Helper()
	for _, table := range tables {
		var installed bool
		if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.'||$1) IS NOT NULL`, table).Scan(&installed); e != nil {
			t.Fatal(e)
		}
		if installed {
			if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT ON "+table+" TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
				t.Fatal(e)
			}
		}
	}
}

// GrantRehireCommands provisions only the disposable ordinary test role.
func (f *Fixture) GrantRehireCommands(t *testing.T) {
	t.Helper()
	var installed bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_employee_rehire_commands') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_employee_rehire_commands TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
			t.Fatal(e)
		}
	}
}

// GrantEmployeeMergeCommands provisions only the disposable ordinary test role.
func (f *Fixture) GrantEmployeeMergeCommands(t *testing.T) {
	t.Helper()
	var installed bool
	if e := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_employee_merge_commands') IS NOT NULL`).Scan(&installed); e != nil {
		t.Fatal(e)
	}
	if installed {
		if _, e := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_employee_merge_commands TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); e != nil {
			t.Fatal(e)
		}
	}
}

// GrantDeviceCommands provisions only the disposable ordinary test role. Source
// rows retain real locks/proof checks; no privileged verifier replaces them.
func (f *Fixture) GrantDeviceCommands(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_device_commands') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_device_commands TO "+role+
			";GRANT SELECT,INSERT,UPDATE ON org_device_enrollments TO "+role+
			";GRANT SELECT,UPDATE ON accounts,account_session_families,identity_keys,identity_contributors,identity_challenges,account_contributor_bindings TO "+role+
			";GRANT SELECT ON payment_billing_exits TO "+role); err != nil {
			t.Fatal(err)
		}
	}
	// BR-IDN-039: the last record that arrived from each device.
	f.grantRead(t, "org_sync_operations")
}

// GrantFleetUsage provisions only the columns read by the installed current
// unit-usage projection. Earlier embedded migration images remain unchanged.
func (f *Fixture) GrantFleetUsage(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_assets') IS NOT NULL AND to_regclass('public.org_asset_unit_allocations') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,id,state) ON org_assets TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()+";GRANT SELECT(org_id,asset_id,unit_id,ended_at) ON org_asset_unit_allocations TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	// EMP-FLEET-005 unit and cost-centre usage read only these period columns.
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_asset_unit_periods') IS NOT NULL AND to_regclass('public.org_asset_cost_centre_periods') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id,unit_id,valid_to) ON org_asset_unit_periods TO "+role+";GRANT SELECT(org_id,asset_id,cost_centre_id,valid_to) ON org_asset_cost_centre_periods TO "+role); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_held_fuelings_asset_lookup') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id) ON org_held_fuelings TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_held_costs') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id) ON org_held_costs TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	// A retained tracker counts as usage. The fleet guard never needs its
	// label, external device identifier or connection configuration.
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_vehicle_trackers') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id) ON org_vehicle_trackers TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	// The unit and centre guard count open budgets. Asset usage sees
	// only the identity of a vehicle with a retained orphan operation.
	if err := f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000313')`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,unit_id,cost_centre_id,period_end) ON org_budget_lines TO "+role+
			";GRANT SELECT(org_id,asset_id) ON org_trip_orphan_costs TO "+role); err != nil {
			t.Fatal(err)
		}
	}
	// They count open trips too.
	if err := f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000581')`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,unit_id,cost_centre_id,state) ON org_trips TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantAssignmentReductions provisions only the columns the installed
// EMP-FLEET-006 consumers read and write when an employee record becomes
// TERMINATED or an asset DISPOSED: every existing producer (offboarding,
// employee merge, disposal) runs them in its own transaction. Earlier
// embedded migration images remain unchanged.
func (f *Fixture) GrantAssignmentReductions(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_asset_assignments') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,employee_id,asset_id,valid_from,valid_to),UPDATE(valid_to,end_cause,source_revision,end_operation_id,ended_by,end_reason) ON org_asset_assignments TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantReservationReductions provisions only the columns the installed
// EMP-FLEET-007 consumer reads and writes when an asset leaves service:
// every existing deactivation and disposal producer runs it in its own
// transaction. Earlier embedded migration images remain unchanged.
func (f *Fixture) GrantReservationReductions(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_asset_reservations') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id,state,revision,starts_at,ends_at,no_show_tolerance),UPDATE(state,revision,end_cause,source_revision) ON org_asset_reservations TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantMeterUsage adds only the actual columns read by installed asset-use and
// meter-presence guards. It does not authorize reading observation evidence.
func (f *Fixture) GrantMeterUsage(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_meters') IS NOT NULL AND to_regclass('public.org_meter_readings') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,id,asset_id,installed_at,installed_submicro,removed_at) ON org_meters TO "+role+";GRANT SELECT(org_id,meter_id) ON org_meter_readings TO "+role); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_meter_held_readings') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// Asset usage counts held facts; the reading guard checks the reserved
		// held identity. Neither exposes any held value or observation.
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id,reading_id,operation_id) ON org_meter_held_readings TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_fuelings') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// EMP-FUEL-002: asset usage counts fuelings as accepted operations.
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id) ON org_fuelings TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_trips') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// EMP-TRIP-002: asset usage counts trips and held starts; FLEET-003
		// open work reads whether a trip of the asset is in progress; the
		// FLEET-007 active-use source reads which trips hold it at an instant.
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,id,asset_id,state,occurred_at,occurred_submicro) ON org_trips TO "+role+
			";GRANT SELECT(org_id,trip_id,occurred_at,occurred_submicro) ON org_trip_finishes TO "+role+";GRANT SELECT(org_id,asset_id) ON org_trip_held_starts TO "+role); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_work_orders') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// BR-FLEET-010: open work reads the state of the work orders too.
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,asset_id,state) ON org_work_orders TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_trip_transitions') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// EMP-TRIP-011: a cancelled trip holds its asset until its cancellation.
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,trip_id,command,occurred_at,occurred_submicro) ON org_trip_transitions TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_asset_implement_attachments') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		// EMP-FLEET-011: asset usage counts attachments of either asset.
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT(org_id,implement_id,powered_asset_id) ON org_asset_implement_attachments TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantLateIntake provisions the disposable ordinary role for the EMP-OFFL-009
// late decision row and the settings history its window is read from. Earlier
// embedded migration images remain unchanged.
func (f *Fixture) GrantLateIntake(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_sync_late_intakes') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_sync_late_intakes TO "+role+";GRANT SELECT ON org_settings_versions TO "+role); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantStateIntake provisions the disposable ordinary role for the EMP-OFFL-012
// state decision row and the suspension history its assessment reads.
func (f *Fixture) GrantStateIntake(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_sync_state_intakes') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_sync_state_intakes TO "+role+";GRANT SELECT ON org_suspension_periods TO "+role); err != nil {
			t.Fatal(err)
		}
		var vehicleProof bool
		if err := f.Admin.QueryRow(t.Context(), `SELECT to_regprocedure('public.org_sync_vehicle_plan_archive_at(uuid,uuid,timestamptz,timestamptz)') IS NOT NULL`).Scan(&vehicleProof); err != nil {
			t.Fatal(err)
		}
		if vehicleProof {
			if _, err := f.Admin.Exec(t.Context(), "GRANT EXECUTE ON FUNCTION org_sync_vehicle_plan_archive_at(uuid,uuid,timestamptz,timestamptz) TO "+role+
				"; GRANT SELECT ON org_billing_vehicle_plan_archives,org_billing_vehicle_plan_selections,org_asset_lifecycle_events TO "+role); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// GrantReferenceFeed provisions the disposable ordinary role for the
// EMP-OFFL-006 feed log and exactly the fleet columns its projection reads.
func (f *Fixture) GrantReferenceFeed(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_reference_feed_heads') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		role := pgx.Identifier{f.RuntimeRole}.Sanitize()
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_reference_feed_heads TO "+role+";GRANT SELECT,INSERT ON org_reference_feed_entries TO "+role+
			";GRANT SELECT(org_id,id,revision,kind,usage_basis,state,name,fleet_number,plate,unit_id) ON org_assets TO "+role+
			";GRANT SELECT(org_id,id,asset_id,employee_id,kind,valid_from,valid_to) ON org_asset_assignments TO "+role+
			";GRANT SELECT(org_id,id,asset_id,kind,modulus,installed_at,installed_submicro,removed_at) ON org_meters TO "+role+
			";GRANT SELECT(org_id,id,meter_id,closed_at,opened_at,opened_submicro) ON org_meter_segments TO "+role+
			";GRANT SELECT(org_id,asset_id,tank_position,product) ON org_asset_tank_products TO "+role+
			";GRANT SELECT(org_id,asset_id,position,role,capacity,unit) ON org_asset_tanks TO "+role+
			";GRANT SELECT(org_id,meter_id,id,value,occurred_at,occurred_submicro,received_at,origin,state) ON org_meter_readings TO "+role+
			";GRANT SELECT(org_id,meter_id,reading_id,revision,state) ON org_meter_reading_states TO "+role); err != nil {
			t.Fatal(err)
		}
	}
}

// GrantMeterReviews enables current read projections only. The owning command
// fixture must explicitly grant inserts and the item-row lock for decisions.
func (f *Fixture) GrantMeterReviews(t *testing.T) {
	t.Helper()
	var installed bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_sync_review_items') IS NOT NULL AND to_regclass('public.org_meter_held_readings') IS NOT NULL AND to_regclass('public.org_sync_review_resolutions') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT ON org_sync_review_items,org_meter_held_readings,org_sync_review_resolutions,org_sync_operations,org_sync_acknowledgements TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
}
