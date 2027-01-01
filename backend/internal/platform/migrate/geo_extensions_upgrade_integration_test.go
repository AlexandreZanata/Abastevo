//go:build integration

package migrate

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

const unusedGeoExtensions = "drop_unused_geo_extensions.sql"

// chainBefore returns every migration in front of the named one, and that one.
func chainBefore(t *testing.T, label string) (before fstest.MapFS, name string, sql []byte) {
	t.Helper()
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	before = fstest.MapFS{}
	for _, file := range files {
		raw, err := fs.ReadFile(dbmigrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(file, "_"+label) {
			return before, file, raw
		}
		before[file] = &fstest.MapFile{Data: raw}
	}
	t.Fatalf("no migration %s", label)
	return nil, "", nil
}

func upgradeConn(t *testing.T, ctx context.Context, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// installImageExtensions repeats what the database image does for a new
// database, with the extensions that the present image still brings.
func installImageExtensions(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	for _, name := range []string{"fuzzystrmatch", "postgis_tiger_geocoder", "postgis_topology"} {
		var available bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_available_extensions WHERE name=$1)`, name).Scan(&available); err != nil {
			t.Fatal(err)
		}
		if !available {
			continue
		}
		if _, err := conn.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS `+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(ctx, `DO $$ BEGIN EXECUTE format(
		'ALTER DATABASE %I SET search_path = "$user", public, tiger, topology', current_database()); END $$`); err != nil {
		t.Fatal(err)
	}
}

func extensionsAndPath(t *testing.T, ctx context.Context, dsn string) (extensions, path string) {
	t.Helper()
	conn := upgradeConn(t, ctx, dsn)
	if err := conn.QueryRow(ctx, `SELECT (SELECT string_agg(extname,' ' ORDER BY extname) FROM pg_extension), current_setting('search_path')`).Scan(&extensions, &path); err != nil {
		t.Fatal(err)
	}
	return extensions, path
}

func TestUnusedGeoExtensionsLeaveAndTheStationsStay(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	before, name, sql := chainBefore(t, unusedGeoExtensions)
	if _, err := Apply(ctx, dsn, before); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	installImageExtensions(t, ctx, conn)
	if _, err := conn.Exec(ctx, `INSERT INTO directory_stations(id,display_name,state,municipality_code,current_point,current_quality)
		VALUES('00000000-0000-0000-0000-000000000001','Synthetic station','MT','5107909','SRID=4326;POINT(-55.5 -11.86)','reviewed')`); err != nil {
		t.Fatal(err)
	}
	before[name] = &fstest.MapFile{Data: sql}
	if applied, err := Apply(ctx, dsn, before); err != nil || len(applied) != 1 {
		t.Fatalf("applied %v err=%v", applied, err)
	}
	var schemas int
	if err := upgradeConn(t, ctx, dsn).QueryRow(ctx, `SELECT count(*) FROM pg_namespace WHERE nspname IN ('tiger','tiger_data','topology')`).Scan(&schemas); err != nil || schemas != 0 {
		t.Fatalf("left %d schemas err=%v", schemas, err)
	}
	extensions, path := extensionsAndPath(t, ctx, dsn)
	if extensions != "btree_gist pg_trgm plpgsql postgis" || path != `"$user", public` {
		t.Fatalf("extensions %q path %q", extensions, path)
	}
	var near int
	if err := upgradeConn(t, ctx, dsn).QueryRow(ctx, `SELECT count(*) FROM directory_stations
		WHERE ST_DWithin(current_point, 'SRID=4326;POINT(-55.5 -11.861)'::geography, 200)`).Scan(&near); err != nil || near != 1 {
		t.Fatalf("near %d err=%v", near, err)
	}
	if again, err := Apply(ctx, dsn, before); err != nil || len(again) != 0 {
		t.Fatalf("replay %v err=%v", again, err)
	}
}

// A use that nobody knew of stops the migration, and nothing of it stays.
func TestAUsedGeoExtensionStopsTheMigration(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	before, name, sql := chainBefore(t, unusedGeoExtensions)
	if _, err := Apply(ctx, dsn, before); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	installImageExtensions(t, ctx, conn)
	if _, err := conn.Exec(ctx, `CREATE VIEW synthetic_distance AS SELECT levenshtein('a','b') AS distance`); err != nil {
		t.Fatal(err)
	}
	extensionsBefore, pathBefore := extensionsAndPath(t, ctx, dsn)
	before[name] = &fstest.MapFile{Data: sql}
	if _, err := Apply(ctx, dsn, before); err == nil {
		t.Fatal("an extension in use was dropped")
	}
	if extensions, path := extensionsAndPath(t, ctx, dsn); extensions != extensionsBefore || path != pathBefore {
		t.Fatalf("left %q %q, had %q %q", extensions, path, extensionsBefore, pathBefore)
	}
}

// A search path that somebody chose is not the one of the image.
func TestAChosenSearchPathStays(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	before, name, sql := chainBefore(t, unusedGeoExtensions)
	if _, err := Apply(ctx, dsn, before); err != nil {
		t.Fatal(err)
	}
	if _, err := upgradeConn(t, ctx, dsn).Exec(ctx, `DO $$ BEGIN EXECUTE format(
		'ALTER DATABASE %I SET search_path = public', current_database()); END $$`); err != nil {
		t.Fatal(err)
	}
	before[name] = &fstest.MapFile{Data: sql}
	if _, err := Apply(ctx, dsn, before); err != nil {
		t.Fatal(err)
	}
	if _, path := extensionsAndPath(t, ctx, dsn); path != "public" {
		t.Fatalf("path %q", path)
	}
}
