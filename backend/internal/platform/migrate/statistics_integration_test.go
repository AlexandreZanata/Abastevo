//go:build integration

package migrate

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
)

// The first file is the state in production: filled and known to the planner.
var searchedTable = fstest.MapFS{
	"000001_sellers.sql": {Data: []byte(`
		CREATE TABLE sellers (id int PRIMARY KEY, name text NOT NULL, search_name text GENERATED ALWAYS AS (lower(name)) STORED);
		INSERT INTO sellers SELECT n, 'Posto ' || n FROM generate_series(1, 5000) n;
		CREATE TABLE cities AS SELECT n AS id, 'Cidade ' || n AS name FROM generate_series(1, 5000) n;
		CREATE TABLE settings AS SELECT 1 AS id;
		ANALYZE sellers; ANALYZE cities; ANALYZE settings;`)},
}

func withMigration(name, sql string) fstest.MapFS {
	files := fstest.MapFS{name: {Data: []byte(sql)}}
	for file, data := range searchedTable {
		files[file] = data
	}
	return files
}

func unknownColumns(t *testing.T, conn *pgx.Conn, table string) []string {
	t.Helper()
	rows, err := conn.Query(t.Context(), `
		SELECT attname::text FROM pg_attribute WHERE attrelid = $1::text::regclass AND attnum > 0 AND NOT attisdropped
		EXCEPT SELECT attname::text FROM pg_stats WHERE tablename = $1 ORDER BY 1`, table)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// On 2026-12-25 a migration changed the expression of the searched column. Its
// statistics went away and the station search took 77 ms in place of 3 until
// somebody ran ANALYZE.
func TestARewrittenColumnIsKnownToThePlannerAgain(t *testing.T) {
	for name, change := range map[string]string{
		"expression": "ALTER TABLE sellers ALTER COLUMN search_name SET EXPRESSION AS (upper(name));",
		"type":       "ALTER TABLE cities ALTER COLUMN name TYPE varchar(80) USING left(name, 80);",
		"new column": "ALTER TABLE sellers ADD COLUMN state text NOT NULL DEFAULT 'SP';",
	} {
		t.Run(name, func(t *testing.T) {
			dsn := freshDB(t, testDSN(t))
			if _, err := Apply(t.Context(), dsn, withMigration("000002_change.sql", change)); err != nil {
				t.Fatal(err)
			}
			conn := session(t, dsn)
			table := strings.Fields(change)[2]
			if len(unknownColumns(t, conn, table)) == 0 {
				t.Fatal("the migration kept every statistic: this case proves nothing")
			}
			analyzed, err := RefreshStatistics(t.Context(), dsn)
			if err != nil || !slices.Equal(analyzed, []string{table}) {
				t.Fatalf("analyzed %v, %v; want only %s", analyzed, err, table)
			}
			if left := unknownColumns(t, conn, table); len(left) != 0 {
				t.Fatalf("the planner still knows nothing about %v", left)
			}
			if again, err := RefreshStatistics(t.Context(), dsn); err != nil || len(again) != 0 {
				t.Fatalf("a second run analyzed %v, %v; want nothing", again, err)
			}
		})
	}
}

// The release never waits for the upkeep of one table, nor leaves the others behind.
func TestABusyTableDoesNotHoldTheStatisticsOfTheOthers(t *testing.T) {
	dsn := freshDB(t, testDSN(t))
	files := withMigration("000002_change.sql", `
		ALTER TABLE cities ADD COLUMN state text NOT NULL DEFAULT 'SP';
		ALTER TABLE sellers ADD COLUMN state text NOT NULL DEFAULT 'SP';`)
	if _, err := Apply(t.Context(), dsn, files); err != nil {
		t.Fatal(err)
	}
	conn := session(t, dsn)
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), "LOCK TABLE cities IN SHARE UPDATE EXCLUSIVE MODE"); err != nil { // what a running VACUUM holds
		t.Fatal(err)
	}
	started := time.Now()
	analyzed, err := RefreshStatistics(t.Context(), dsn)
	if waited := time.Since(started); waited > 15*time.Second {
		t.Fatalf("waited %s for a busy table", waited)
	}
	if err == nil || !strings.Contains(err.Error(), "cities") {
		t.Fatalf("error %v does not name the busy table", err)
	}
	if !slices.Equal(analyzed, []string{"sellers"}) {
		t.Fatalf("analyzed %v, want the free table", analyzed)
	}
}
