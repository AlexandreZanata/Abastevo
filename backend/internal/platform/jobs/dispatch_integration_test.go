//go:build integration

package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func testDSNJobs(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("integration database unreachable at %s: %v (start it: docker compose -f infra/compose.dev.yml up -d db)", dsn, err)
	}
	defer conn.Close(ctx)
	return dsn
}

func freshDispatcher(t *testing.T, handlers map[string]Handler) (*Dispatcher, *pgxpool.Pool) {
	t.Helper()
	adminDSN := testDSNJobs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("dispatch_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := pgx.Connect(ctx, adminDSN)
		if err != nil {
			t.Errorf("admin connect for drop: %v", err)
			return
		}
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	u.Path = "/" + name
	dsn := u.String()
	if _, err := migratetest.Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	q := NewQueue(pool)
	return &Dispatcher{Queue: q, Handlers: handlers, WorkerID: "test-worker", LeaseTTL: time.Minute, RetryDelay: time.Second}, pool
}

type scriptHandler struct {
	kind    string
	version int
	calls   *int
	fail    error
}

func (s scriptHandler) Kind() string { return s.kind }
func (s scriptHandler) Version() int { return s.version }
func (s scriptHandler) Handle(_ context.Context, _ Job) error {
	*s.calls++
	return s.fail
}

func enqueueRaw(t *testing.T, pool *pgxpool.Pool, kind, payload, dedupe string) {
	t.Helper()
	if _, err := Enqueue(context.Background(), pool, kind, []byte(payload), dedupe, 1, time.Time{}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
}

func jobStatus(t *testing.T, pool *pgxpool.Pool, dedupe string) (string, int) {
	t.Helper()
	var status string
	var attempts int
	err := pool.QueryRow(context.Background(),
		`SELECT status, attempts FROM job_queue WHERE dedupe_key = $1`, dedupe).Scan(&status, &attempts)
	if err != nil {
		t.Fatal(err)
	}
	return status, attempts
}

func TestUnknownKindAndVersionParkDead(t *testing.T) {
	var calls int
	d, pool := freshDispatcher(t, map[string]Handler{
		"known": scriptHandler{kind: "known", version: 2, calls: &calls},
	})
	ctx := context.Background()
	enqueueRaw(t, pool, "mystery", `{"version":1}`, "u1")
	enqueueRaw(t, pool, "known", `{"version":1}`, "u2")
	enqueueRaw(t, pool, "known", `{"version":2}`, "u3")
	for i := 0; i < 3; i++ {
		found, err := d.RunOnce(ctx)
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if !found {
			t.Fatalf("run %d found nothing", i)
		}
	}
	if status, _ := jobStatus(t, pool, "u1"); status != "dead" {
		t.Errorf("unknown kind = %q, want dead", status)
	}
	if status, _ := jobStatus(t, pool, "u2"); status != "dead" {
		t.Errorf("version mismatch = %q, want dead", status)
	}
	if status, _ := jobStatus(t, pool, "u3"); status != "done" {
		t.Errorf("valid = %q, want done", status)
	}
	if calls != 1 {
		t.Errorf("handler calls = %d, want exactly the valid job", calls)
	}
}

// During a release the leaving worker can claim a job that only the arriving one
// knows, so that job waits for it instead of spending every attempt at once.
func TestAJobOfTheNextReleaseWaitsForItsWorker(t *testing.T) {
	var calls int
	old, pool := freshDispatcher(t, map[string]Handler{"known": scriptHandler{kind: "known", version: 1, calls: &calls}})
	ctx := context.Background()
	for _, kind := range []string{"new-kind", "known"} {
		if _, err := Enqueue(ctx, pool, kind, []byte(`{"version":2}`), kind, 5, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	for old.RetryDelay = time.Minute; ; {
		if found, err := old.RunOnce(ctx); err != nil {
			t.Fatal(err)
		} else if !found {
			break
		}
	}
	for _, kind := range []string{"new-kind", "known"} {
		if status, attempts := jobStatus(t, pool, kind); status != "queued" || attempts != 1 {
			t.Fatalf("%s after the old worker = %s with %d attempts, want one attempt and a wait", kind, status, attempts)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE job_queue SET not_before = now()`); err != nil {
		t.Fatal(err)
	}
	arriving := &Dispatcher{Queue: old.Queue, WorkerID: "next", Handlers: map[string]Handler{
		"new-kind": scriptHandler{kind: "new-kind", version: 2, calls: &calls}, "known": scriptHandler{kind: "known", version: 2, calls: &calls}}}
	for range 2 {
		if _, err := arriving.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("the next worker handled %d of 2 jobs", calls)
	}
}

func TestHandlerErrorRetriesThenParks(t *testing.T) {
	var calls int
	d, pool := freshDispatcher(t, map[string]Handler{
		"flaky": scriptHandler{kind: "flaky", version: 1, calls: &calls, fail: errors.New("boom")},
	})
	ctx := context.Background()
	enqueueRaw(t, pool, "flaky", `{"version":1}`, "f1")
	found, err := d.RunOnce(ctx)
	if err != nil || !found {
		t.Fatalf("run = %v, %v", found, err)
	}
	if status, attempts := jobStatus(t, pool, "f1"); status != "dead" || attempts != 1 {
		t.Errorf("after cap = %q attempts %d, want dead/1", status, attempts)
	}
	if calls != 1 {
		t.Errorf("calls = %d", calls)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	d, _ := freshDispatcher(t, map[string]Handler{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := d.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("run = %v, want canceled", err)
	}
}

func TestSchedulerDedupeAndDisabled(t *testing.T) {
	d, pool := freshDispatcher(t, map[string]Handler{})
	_ = d
	ctx := context.Background()
	now := time.Date(2026, 9, 28, 15, 4, 0, 0, time.UTC)
	sched := NewScheduler(pool, []Schedule{
		{Name: "daily", Kind: "import", Version: 1, Interval: 24 * time.Hour, Enabled: true,
			Build: func(period string) map[string]any { return map[string]any{"period": period} }},
		{Name: "off", Kind: "import", Version: 1, Interval: time.Hour, Enabled: false, Reason: "D05 pending",
			Build: func(period string) map[string]any { return map[string]any{"period": period} }},
	})
	sched.now = func() time.Time { return now }
	if _, err := sched.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := sched.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM job_queue").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("rows = %d, want exactly one (restart-safe dedupe)", n)
	}
	sched.now = func() time.Time { return now.Add(25 * time.Hour) }
	if _, err := sched.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM job_queue").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("rows = %d, want one per period", n)
	}
}

type backoffHandler struct {
	scriptHandler
	delay time.Duration
}

func (b backoffHandler) RetryDelay(attempts int32) time.Duration {
	return time.Duration(attempts) * b.delay
}

func TestHandlerOwnsItsRetryDelay(t *testing.T) {
	var calls int
	failing := scriptHandler{kind: "slow", version: 1, calls: &calls, fail: errors.New("provider down")}
	d, pool := freshDispatcher(t, map[string]Handler{
		"slow":  backoffHandler{scriptHandler: failing, delay: time.Hour},
		"plain": backoffHandler{scriptHandler: scriptHandler{kind: "plain", version: 1, calls: &calls, fail: errors.New("provider down")}},
	})
	ctx := context.Background()
	for _, kind := range []string{"slow", "plain"} {
		if _, err := Enqueue(ctx, pool, kind, []byte(`{"version":1}`), kind, 3, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if found, err := d.RunOnce(ctx); err != nil || !found {
			t.Fatalf("run %s: %v", kind, err)
		}
	}
	wait := func(kind string) (seconds float64) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT extract(epoch FROM not_before - now())::float8 FROM job_queue WHERE dedupe_key = $1 AND status = 'queued'`, kind).Scan(&seconds); err != nil {
			t.Fatal(err)
		}
		return seconds
	}
	if got := wait("slow"); got < 3500 || got > 3600 {
		t.Fatalf("handler delay ignored: %.0fs", got)
	}
	// A zero delay falls back to the dispatcher default.
	if got := wait("plain"); got > 1 {
		t.Fatalf("default delay lost: %.0fs", got)
	}
}
