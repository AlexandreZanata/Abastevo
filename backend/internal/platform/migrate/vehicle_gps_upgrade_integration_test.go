//go:build integration

package migrate

import (
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

func TestVehicleGPSMigrationRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	const migration = "000522_tracking_vehicle_gps_source.sql"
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
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid='org_tracking_live_positions'::regclass AND conname='org_tracking_live_positions_source_check' AND pg_get_constraintdef(oid) LIKE '%PHONE%' AND pg_get_constraintdef(oid) NOT LIKE '%VEHICLE_GPS%') AND NOT EXISTS(SELECT FROM schema_migrations WHERE version='000522')`).Scan(&clean); err != nil || !clean {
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
	if err := conn.QueryRow(ctx, `SELECT count(*)=1 FROM pg_constraint
      WHERE conrelid='org_tracking_live_positions'::regclass AND conname='org_tracking_live_positions_source_check'
      AND pg_get_constraintdef(oid) LIKE '%PHONE%' AND pg_get_constraintdef(oid) LIKE '%VEHICLE_GPS%'`).Scan(&current); err != nil || !current {
		t.Fatal("live projection source migration did not converge", err)
	}
}
