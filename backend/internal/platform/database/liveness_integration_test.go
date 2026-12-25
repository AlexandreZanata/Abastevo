//go:build integration

package database

import (
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A database that restarts in less than a second leaves a pool full of dead
// connections that were used a moment ago. None of them may reach a reader.
func TestRecentlyUsedConnectionsClosedByTheServerAreNotHandedOut(t *testing.T) {
	const conns = 8
	opts := DefaultOptions()
	opts.MaxConns, opts.MinConns = conns, 0
	pool, err := Open(t.Context(), testDSN(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	admin, err := pgxpool.New(t.Context(), testDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()

	// held runs work on every connection of the pool at the same time.
	held := func(work func(*pgxpool.Conn) error) (failed int) {
		var mu sync.Mutex
		var all sync.WaitGroup
		ready := make(chan struct{})
		var arrived sync.WaitGroup
		arrived.Add(conns)
		for range conns {
			all.Go(func() {
				conn, err := pool.Underlying().Acquire(t.Context())
				arrived.Done()
				if err == nil {
					defer conn.Release()
					<-ready
					err = work(conn)
				}
				if err != nil {
					mu.Lock()
					failed++
					mu.Unlock()
					t.Log(err)
				}
			})
		}
		arrived.Wait()
		close(ready)
		all.Wait()
		return failed
	}

	// After a second the pool checks each connection anyway, and a slow round proves nothing.
	for range 10 {
		var mu sync.Mutex
		var pids []int32
		if failed := held(func(conn *pgxpool.Conn) error {
			mu.Lock()
			pids = append(pids, int32(conn.Conn().PgConn().PID()))
			mu.Unlock()
			return conn.Ping(t.Context())
		}); failed != 0 || len(pids) != conns {
			t.Fatalf("%d of %d connections failed before the loss", failed, conns)
		}
		used := time.Now()
		if _, err := admin.Exec(t.Context(), `SELECT pg_terminate_backend(pid, 5000) FROM unnest($1::int[]) AS pid`, pids); err != nil {
			t.Fatal(err)
		}
		failed := held(func(conn *pgxpool.Conn) error {
			var one int
			return conn.QueryRow(t.Context(), "SELECT 1").Scan(&one)
		})
		if time.Since(used) > time.Second {
			continue
		}
		if failed != 0 {
			t.Errorf("%d of %d reads failed after the server closed the connections", failed, conns)
		}
		return
	}
	t.Fatal("no round took less than a second")
}

// A quiet connection costs no round trip, and one with a pending notice stays in use.
func TestTheSocketTellsWhetherTheServerSpoke(t *testing.T) {
	conn, err := pgxpool.New(t.Context(), testDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	held, err := conn.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if _, err := held.Exec(t.Context(), "LISTEN liveness_probe"); err != nil {
		t.Fatal(err)
	}
	socket := held.Conn().PgConn().Conn()
	if spoken(socket) {
		t.Fatal("a quiet connection reads as spoken")
	}
	if _, err := conn.Exec(t.Context(), "NOTIFY liveness_probe"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !spoken(socket); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the notice was not seen")
		}
	}
	if err := held.Ping(t.Context()); err != nil {
		t.Fatalf("the connection with a notice: %v", err)
	}
	if spoken(socket) {
		t.Error("the ping left the notice on the socket")
	}
}
