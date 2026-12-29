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

// A request may take the same tables in the other order: the company record
// after its audit event, while a file takes the audit after the record. Each
// side then waits for the other and PostgreSQL ends one of them.
func TestApplyTriesAgainAfterADeadlock(t *testing.T) {
	dsn := freshDB(t, testDSN(t))
	run := func(conn *pgx.Conn, statements ...string) {
		t.Helper()
		for _, statement := range statements {
			if _, err := conn.Exec(t.Context(), statement); err != nil {
				t.Fatal(statement, err)
			}
		}
	}
	request, watch := session(t, dsn), session(t, dsn)
	// The request looks for a deadlock much later than the migration, so the
	// migration is always the side that ends. The advisory lock stops the
	// migration between its two tables until the request waits for the first.
	run(request, "CREATE TABLE companies (id int)", "CREATE TABLE audit (id int)", "SET deadlock_timeout = '1min'", "BEGIN", "INSERT INTO audit VALUES (1)")
	run(watch, "SELECT pg_advisory_lock(1)")
	type result struct {
		applied []string
		err     error
	}
	finished := make(chan result, 1)
	go func() {
		applied, err := apply(t.Context(), dsn, fstest.MapFS{"000001_both.sql": {Data: []byte(`ALTER TABLE companies ADD COLUMN name text;
			SELECT pg_advisory_xact_lock(1); ALTER TABLE audit ADD COLUMN note text;`)}},
			lockPatience{wait: 30 * time.Second, pause: 50 * time.Millisecond, total: 2 * time.Minute})
		finished <- result{applied, err}
	}()
	waits := func(lock string) {
		t.Helper()
		for waiting := false; !waiting; time.Sleep(20 * time.Millisecond) {
			if err := watch.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted AND "+lock+")").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
		}
	}
	waits("locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())")
	served := make(chan error, 1)
	go func() {
		_, err := request.Exec(t.Context(), "INSERT INTO companies VALUES (1); COMMIT")
		served <- err
	}()
	waits("relation = 'companies'::regclass")
	run(watch, "SELECT pg_advisory_unlock(1)")
	if err := <-served; err != nil {
		t.Fatal("the request did not end: ", err)
	}
	got := <-finished
	if got.err != nil || len(got.applied) != 1 {
		t.Fatalf("applied %v, %v after the deadlock, want the migration", got.applied, got.err)
	}
	// A session reports its deadlock when it ends, a moment after the run.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var deadlocks int
		if err := watch.QueryRow(t.Context(), "SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()").Scan(&deadlocks); err != nil {
			t.Fatal(err)
		}
		if deadlocks == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the test made %d deadlocks, want one", deadlocks)
		}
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
