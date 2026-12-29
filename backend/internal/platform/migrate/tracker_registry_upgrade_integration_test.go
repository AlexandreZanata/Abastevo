//go:build integration

package migrate

import (
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

func TestTrackerRegistryMigrationRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	const migration = "000523_company_vehicle_trackers.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name > migration {
			continue
		}
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: raw}
	}
	sql, err := fs.ReadFile(dbmigrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	chain[migration].Data = append(sql, []byte("\nSELECT 1/0;")...)
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("injected failure ignored")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var clean bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('org_vehicle_trackers') IS NULL
 AND NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='org_telematics_evidence'::regclass AND attname='tracker_id')
 AND NOT EXISTS(SELECT FROM schema_migrations WHERE version='000523')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("partial migration: %v", err)
	}
	chain[migration].Data = sql
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	var current bool
	if err := conn.QueryRow(ctx, `SELECT relrowsecurity AND relforcerowsecurity AND
 EXISTS(SELECT FROM pg_attribute WHERE attrelid='org_telematics_evidence'::regclass AND attname='tracker_id') AND
 EXISTS(SELECT FROM pg_constraint WHERE conrelid='org_vehicle_trackers'::regclass AND confrelid='org_assets'::regclass) AND
 EXISTS(SELECT FROM pg_constraint WHERE conrelid='org_vehicle_trackers'::regclass AND confrelid='org_connections'::regclass)
 FROM pg_class WHERE oid='org_vehicle_trackers'::regclass`).Scan(&current); err != nil || !current {
		t.Fatal("tracker registry migration did not converge", err)
	}
}
