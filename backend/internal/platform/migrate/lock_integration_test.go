//go:build integration

package migrate

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
)

// heldTable gives a database with one table that a long reader keeps open, as
// an export or the daily dump does.
func heldTable(t *testing.T) (dsn string, release func()) {
	t.Helper()
	dsn = freshDB(t, testDSN(t))
	reader := session(t, dsn)
	for _, statement := range []string{"CREATE TABLE prices (id int)", "BEGIN", "SELECT * FROM prices"} {
		if _, err := reader.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return dsn, func() {
		if _, err := reader.Exec(t.Context(), "COMMIT"); err != nil {
			t.Error(err)
		}
	}
}

func session(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

var addColumn = fstest.MapFS{
	"000001_before.sql": {Data: []byte("CREATE TABLE unrelated (id int);")},
	"000002_column.sql": {Data: []byte("CREATE TABLE half (id int); ALTER TABLE prices ADD COLUMN cents int;")},
}

// A migration that waits for a table queues every later reader of that table
// behind itself, so it must give up long before a request does, and try again.
func TestApplyLetsReadersPassWhileATableIsHeld(t *testing.T) {
	dsn, release := heldTable(t)
	type result struct {
		applied []string
		err     error
	}
	finished := make(chan result, 1)
	go func() {
		applied, err := Apply(t.Context(), dsn, addColumn)
		finished <- result{applied, err}
	}()
	other := session(t, dsn)
	for waiting := false; !waiting; time.Sleep(20 * time.Millisecond) {
		if err := other.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted AND relation = 'prices'::regclass)`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := other.Exec(ctx, "SELECT * FROM prices"); err != nil {
		t.Fatalf("a reader waited %v behind the migration: %v", time.Since(start).Round(time.Second), err)
	}
	release()
	got := <-finished
	if got.err != nil || len(got.applied) != 2 {
		t.Fatalf("applied %v, %v once the table was free, want both migrations", got.applied, got.err)
	}
}

// A table that never comes free ends the run in bounded time, says so, and
// leaves the schema as the running version knows it.
func TestApplyGivesUpOnATableThatStaysHeld(t *testing.T) {
	dsn, release := heldTable(t)
	defer release()
	patience := lockPatience{wait: 100 * time.Millisecond, pause: 50 * time.Millisecond, total: 800 * time.Millisecond}
	start := time.Now()
	applied, err := apply(t.Context(), dsn, addColumn, patience)
	took := time.Since(start)
	if err == nil || applied != nil || !strings.Contains(err.Error(), "000002_column.sql not applied: other sessions kept its tables locked") {
		t.Fatalf("applied %v, error %v", applied, err)
	}
	if took < patience.total/2 || took > patience.total+2*time.Second {
		t.Fatalf("gave up after %v, want about %v", took, patience.total)
	}
	var first, second, half bool
	if err := session(t, dsn).QueryRow(t.Context(), `SELECT
		EXISTS (SELECT FROM schema_migrations WHERE version = '000001'), EXISTS (SELECT FROM schema_migrations WHERE version = '000002'),
		to_regclass('half') IS NOT NULL`).Scan(&first, &second, &half); err != nil {
		t.Fatal(err)
	}
	if !first || second || half {
		t.Fatalf("recorded 000001 %v and 000002 %v, half of it left %v", first, second, half)
	}
}

// Only a lock is worth another try.
func TestApplyDoesNotRepeatABrokenMigration(t *testing.T) {
	dsn := freshDB(t, testDSN(t))
	start := time.Now()
	_, err := Apply(t.Context(), dsn, fstest.MapFS{"000001_broken.sql": {Data: []byte("CREATE TABEL x (id int);")}})
	if err == nil || !strings.Contains(err.Error(), "migrate: apply 000001") || time.Since(start) > releasePatience.pause {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}
