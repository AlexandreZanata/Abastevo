//go:build integration

package migrate

import (
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

func TestCrashCountsMigrationRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	const migration = "000520_crash_counts.sql"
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
	if err := conn.QueryRow(ctx, `SELECT to_regclass('android_crash_counts') IS NULL AND NOT EXISTS(SELECT FROM schema_migrations WHERE version='000520')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("partial migration: %v", err)
	}
	chain[migration].Data = sql
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO android_crash_counts(day,signature,report) VALUES(current_date,repeat('a',64),'{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM android_crash_counts").Scan(&n); err != nil || n != 1 {
		t.Fatalf("replay changed data: %v", err)
	}
}
