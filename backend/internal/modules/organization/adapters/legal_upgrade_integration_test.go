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

func TestLegalPopulatedUpgradeRecoversConstraintsAndOrdinaryOwnership(t *testing.T) {
	const name = "000173_legal_declarations.sql"
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "schema_min_supported" && entry.Name() >= name {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	created, _, err := onboarding.Create(t.Context(), actor, onboardingCommand(t, onboardingID(t)))
	if err != nil {
		t.Fatal(err)
	}
	org := created.OrgID.String()
	event, job := onboardingID(t), onboardingID(t)
	if _, err := f.Admin.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,'org.example.changed','example',$1,$4)`, org, event, actor.AccountID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Admin.Exec(t.Context(), `INSERT INTO org_event_intents(org_id,event_id,consumer,event_name,target_type,target_id,revision,command_hash,job_id) VALUES($1,$2,'projection.refresh','org.example.changed','example',$1,1,$3,$4)`, org, event, strings.Repeat("a", 64), job); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Admin.Exec(t.Context(), `INSERT INTO directory_stations(id,display_name) VALUES($1,'Prior synthetic public row')`, onboardingID(t)); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(o) ORDER BY org_id) FROM organizations o),(SELECT jsonb_agg(to_jsonb(u) ORDER BY org_id,id) FROM org_units u),(SELECT jsonb_agg(to_jsonb(a) ORDER BY org_id,operation_id) FROM org_audit_events a),(SELECT jsonb_agg(to_jsonb(e) ORDER BY org_id,event_id,consumer) FROM org_event_intents e),(SELECT jsonb_agg(to_jsonb(m) ORDER BY org_id,id) FROM org_memberships m),(SELECT jsonb_agg(to_jsonb(r) ORDER BY org_id,id) FROM org_role_assignments r),(SELECT jsonb_agg(to_jsonb(d) ORDER BY id) FROM directory_stations d))::text`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	constraints := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT string_agg(conname||':'||pg_get_constraintdef(oid),'|' ORDER BY conname) FROM pg_constraint WHERE conrelid IN ('org_audit_events'::regclass,'org_event_intents'::regclass) AND contype='c'`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before, oldConstraints := snapshot(), constraints()
	migrator := f.RuntimeRole + "_legal_migrator"
	role := pgx.Identifier{migrator}.Sanitize()
	if _, err := f.Admin.Exec(t.Context(), "CREATE ROLE "+role+" NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE; GRANT USAGE,CREATE ON SCHEMA public TO "+role+"; GRANT SELECT,INSERT ON schema_migrations TO "+role+"; GRANT REFERENCES ON organizations,accounts TO "+role+"; ALTER TABLE org_audit_events OWNER TO "+role+"; ALTER TABLE org_event_intents OWNER TO "+role); err != nil {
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
	query := location.Query()
	query.Set("options", "-c role="+migrator)
	location.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	raw, err := fs.ReadFile(migrations.Files, name)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{name: &fstest.MapFile{Data: append(append([]byte(nil), raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(t.Context(), location.String(), broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatal("did not reach injected failure", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('org_legal_entities') IS NULL AND to_regclass('org_establishments') IS NULL AND to_regclass('org_legal_commands') IS NULL AND to_regprocedure('org_legal_cpf_valid(text)') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000173')`).Scan(&clean); err != nil || !clean {
		t.Fatal("incomplete legal migration rollback", err)
	}
	if snapshot() != before || constraints() != oldConstraints {
		t.Fatal("failed migration changed old data or constraints")
	}
	current := fstest.MapFS{}
	for path, data := range previous {
		current[path] = data
	}
	current[name] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(t.Context(), location.String(), current); err != nil || len(applied) != 1 || applied[0] != "000173" {
		t.Fatal("migration recovery", applied, err)
	}
	if snapshot() != before {
		t.Fatal("migration changed prior rows")
	}
	if constraints() == oldConstraints {
		t.Fatal("new source vocabulary was not applied")
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous image incompatible", err)
	}
	if applied, err := migratetest.Apply(t.Context(), location.String(), current); err != nil || len(applied) != 0 {
		t.Fatal("upgrade replay", applied, err)
	}
	if err := f.Admin.QueryRow(t.Context(), `SELECT NOT rolsuper AND NOT rolbypassrls AND NOT rolcanlogin AND (SELECT count(*)=3 AND bool_and(relrowsecurity AND relforcerowsecurity AND relowner=(SELECT oid FROM pg_roles WHERE rolname=$1)) FROM pg_class WHERE oid IN ('org_legal_entities'::regclass,'org_establishments'::regclass,'org_legal_commands'::regclass)) FROM pg_roles WHERE rolname=$1`, migrator).Scan(&clean); err != nil || !clean {
		t.Fatal("ordinary ownership/forced RLS missing", err)
	}
	fx := legalFixtureFor(t, f, onboarding, actor, flags)
	result, replay, err := fx.write(t, legalCommand(t, onboardingID(t), true, 25))
	if err != nil || replay || result.State != "DECLARED" {
		t.Fatal("ordinary-owned post-upgrade write failed", err)
	}
}
