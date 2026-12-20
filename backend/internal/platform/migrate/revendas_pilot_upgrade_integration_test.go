//go:build integration

package migrate

import (
	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// Verify each DDL boundary independently, including the replaced constraint.
func TestFreePilotAndRevendasUpgradeRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name >= "000323" {
			continue
		}
		body, e := fs.ReadFile(dbmigrations.Files, name)
		if e != nil {
			t.Fatal(e)
		}
		chain[name] = &fstest.MapFile{Data: body}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES (gen_random_uuid(),'synthetic-retained','active')"); err != nil {
		t.Fatal(err)
	}
	for _, upgrade := range []struct{ name, probe string }{
		{"000323_enterprise_free_pilot.sql", "SELECT position('enterprise-free-pilot-v1' in pg_get_constraintdef(oid))>0 FROM pg_constraint WHERE conrelid='org_onboarding_commands'::regclass AND conname='org_onboarding_commands_check'"},
		{"000324_revendas_billing.sql", "SELECT to_regclass('revendas_checkouts') IS NOT NULL"},
		{"000325_revendas_proposals.sql", "SELECT to_regclass('revendas_proposals') IS NOT NULL"},
	} {
		body, e := fs.ReadFile(dbmigrations.Files, upgrade.name)
		if e != nil {
			t.Fatal(e)
		}
		chain[upgrade.name] = &fstest.MapFile{Data: append([]byte(string(body)), []byte("\nSELECT 1/0;")...)}
		if _, e = Apply(ctx, dsn, chain); e == nil {
			t.Fatal("commit after error", upgrade.name)
		}
		var exists bool
		if e = conn.QueryRow(ctx, upgrade.probe).Scan(&exists); e != nil || exists {
			t.Fatal("incomplete rollback", upgrade.name, e)
		}
		chain[upgrade.name] = &fstest.MapFile{Data: body}
		applied, e := Apply(ctx, dsn, chain)
		if e != nil || len(applied) != 1 || !strings.HasPrefix(upgrade.name, applied[0]) {
			t.Fatal("retry", upgrade.name, e)
		}
		if e = conn.QueryRow(ctx, upgrade.probe).Scan(&exists); e != nil || !exists {
			t.Fatal("missing object", upgrade.name, e)
		}
	}
	var n int
	if err = conn.QueryRow(ctx, "SELECT count(*) FROM accounts WHERE alias='synthetic-retained' AND status='active'").Scan(&n); err != nil || n != 1 {
		t.Fatal("account lost", err)
	}
}
