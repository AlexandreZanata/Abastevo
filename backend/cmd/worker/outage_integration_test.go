//go:build integration

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/jackc/pgx/v5/pgxpool"
)

// databaseLink is a TCP path to the test database that a test can cut and
// restore, like a database pod that restarts.
type databaseLink struct {
	listener net.Listener
	target   string
	mu       sync.Mutex
	down     bool
	conns    map[net.Conn]bool
}

func newDatabaseLink(t *testing.T, target string) *databaseLink {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	link := &databaseLink{listener: listener, target: target, conns: map[net.Conn]bool{}}
	t.Cleanup(func() { _ = listener.Close(); link.cut() })
	go link.serve()
	return link
}

func (l *databaseLink) serve() {
	for {
		client, err := l.listener.Accept()
		if err != nil {
			return
		}
		go l.forward(client)
	}
}

func (l *databaseLink) forward(client net.Conn) {
	defer client.Close()
	l.mu.Lock()
	down := l.down
	l.mu.Unlock()
	if down {
		return
	}
	server, err := net.Dial("tcp", l.target)
	if err != nil {
		return
	}
	defer server.Close()
	l.mu.Lock()
	if l.down {
		l.mu.Unlock()
		return
	}
	l.conns[client], l.conns[server] = true, true
	l.mu.Unlock()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(server, client); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, server); done <- struct{}{} }()
	<-done
	l.mu.Lock()
	delete(l.conns, client)
	delete(l.conns, server)
	l.mu.Unlock()
}

func (l *databaseLink) cut() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = true
	for conn := range l.conns {
		_ = conn.Close()
	}
}

func (l *databaseLink) restore() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = false
}

// linkedPool opens a pool that reaches the database of direct through link.
func linkedPool(t *testing.T, direct *pgxpool.Pool) (*pgxpool.Pool, *databaseLink) {
	t.Helper()
	config := direct.Config()
	link := newDatabaseLink(t, net.JoinHostPort(config.ConnConfig.Host, strconv.Itoa(int(config.ConnConfig.Port))))
	dsn, err := url.Parse(config.ConnString())
	if err != nil {
		t.Fatal(err)
	}
	dsn.Host = link.listener.Addr().String()
	pool, err := pgxpool.New(context.Background(), dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, link
}

type outageHandler struct{ handled chan string }

func (outageHandler) Kind() string { return "outage-test" }
func (outageHandler) Version() int { return 1 }
func (h outageHandler) Handle(_ context.Context, job platformjobs.Job) error {
	h.handled <- job.DedupeKey
	return nil
}

func enqueueOutageJob(t *testing.T, direct *pgxpool.Pool, key string) {
	t.Helper()
	if _, err := platformjobs.Enqueue(context.Background(), direct, "outage-test", []byte(`{"version":1}`), key, 3, time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func awaitOutageJob(t *testing.T, handled <-chan string, stopped <-chan error, key string) {
	t.Helper()
	select {
	case got := <-handled:
		if got != key {
			t.Fatalf("handled %q, want %q", got, key)
		}
	case err := <-stopped:
		t.Fatalf("dispatchers stopped: %v", err)
	case <-time.After(45 * time.Second):
		t.Fatalf("job %q was never handled", key)
	}
}

// api and worker share one pod: a worker that exits because the database was
// briefly away also removes the public API from service.
func TestDispatchersOutliveDatabaseOutage(t *testing.T) {
	direct := freshNativeWorkerDB(t)
	pool, link := linkedPool(t, direct)
	handler := outageHandler{handled: make(chan string, 4)}
	queue := platformjobs.NewQueue(pool)
	handlers := map[string]platformjobs.Handler{handler.Kind(): handler}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan error, 1)
	go func() {
		stopped <- runDispatchers(ctx, []*platformjobs.Dispatcher{
			{Queue: queue, Handlers: handlers, WorkerID: "outage-general", ExcludedKinds: []string{"nothing"}},
			{Queue: queue, Handlers: handlers, WorkerID: "outage-other", Kind: "other-kind"},
		})
	}()
	enqueueOutageJob(t, direct, "before")
	awaitOutageJob(t, handler.handled, stopped, "before")

	link.cut()
	select {
	case err := <-stopped:
		t.Fatalf("a database outage ended the worker: %v", err)
	case <-time.After(4 * time.Second):
	}
	enqueueOutageJob(t, direct, "after")
	link.restore()
	awaitOutageJob(t, handler.handled, stopped, "after")

	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("shutdown = %v, want canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("dispatchers did not stop")
	}
}

func TestStartAndSchedulesOutliveDatabaseOutage(t *testing.T) {
	direct := freshNativeWorkerDB(t)
	pool, link := linkedPool(t, direct)
	logger, _ := testLogger(t)
	checker, err := migrate.NewChecker(dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context) error { return checker.Check(ctx, pool) }

	link.cut()
	started := make(chan error, 1)
	go func() { started <- waitForSchema(t.Context(), logger, check) }()
	select {
	case err := <-started:
		t.Fatalf("start ended while the database was away: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
	link.restore()
	select {
	case err := <-started:
		if err != nil {
			t.Fatalf("start after the database returned = %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("start never noticed the database")
	}

	scheduler := platformjobs.NewScheduler(pool, []platformjobs.Schedule{{
		Name: "outage", Kind: "outage-test", Version: 1, Interval: time.Hour, Enabled: true,
		Build: func(string) map[string]any { return map[string]any{} },
	}})
	link.cut()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped, ended := make(chan error, 1), make(chan error, 1)
	go func() {
		ended <- runSchedules(ctx, logger, time.Hour, func(context.Context) {}, func(ctx context.Context) error {
			_, err := scheduler.Tick(ctx)
			return err
		}, stopped)
	}()
	select {
	case err := <-ended:
		t.Fatalf("a failed tick ended the worker: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
	link.restore()
	deadline := time.Now().Add(15 * time.Second)
	for scheduled := 0; scheduled == 0; time.Sleep(50 * time.Millisecond) {
		if err := direct.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind='outage-test'`).Scan(&scheduled); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the schedule was not enqueued after the database returned")
		}
	}

	if _, err := direct.Exec(ctx, `UPDATE schema_migrations SET checksum='modified' WHERE version='000001'`); err != nil {
		t.Fatal(err)
	}
	if err := waitForSchema(ctx, logger, check); err == nil {
		t.Fatal("work started on an incompatible schema")
	}
}
