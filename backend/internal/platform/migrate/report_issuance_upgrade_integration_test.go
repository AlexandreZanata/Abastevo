//go:build integration

package migrate

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestReportIssuanceMigrationRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	const migration = "000525_public_report_issuances.sql"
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
	if err := conn.QueryRow(ctx, `SELECT to_regclass('report_issuances') IS NULL
 AND to_regprocedure('report_issuance_guard()') IS NULL
 AND NOT EXISTS(SELECT FROM schema_migrations WHERE version='000525')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("partial migration: %v", err)
	}
	chain[migration].Data = sql
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}

	// Even the migration owner cannot register a file with no fresh
	// publication in their tenant scope or change previously stored records.
	for _, test := range []struct{ stmt, code string }{
		{`INSERT INTO report_issuances VALUES(repeat('0',64),repeat('1',64),now(),ARRAY[repeat('2',64)],ARRAY[repeat('3',64)])`, "42501"},
		{`INSERT INTO report_issuances VALUES(repeat('0',64),repeat('1',64),now(),ARRAY[NULL::text],ARRAY[repeat('3',64)])`, "23514"},
		{`INSERT INTO report_issuances VALUES(repeat('0',64),repeat('1',64),now(),ARRAY[repeat('2',64)],ARRAY['bad'])`, "23514"},
		{"UPDATE report_issuances SET issued_at=now()", "42501"},
		{"DELETE FROM report_issuances", "42501"},
		{"TRUNCATE report_issuances", "42501"},
	} {
		_, err := conn.Exec(ctx, test.stmt)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != test.code {
			t.Fatalf("guard on %s: %v", test.stmt, err)
		}
	}
}
