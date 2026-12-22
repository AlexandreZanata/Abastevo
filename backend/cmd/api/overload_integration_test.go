//go:build integration

package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// databaseSwitch forwards to the test database until it is stopped, so a test
// can take the database away from one process only.
type databaseSwitch struct {
	mu       sync.Mutex
	target   string
	listener net.Listener
	open     []net.Conn
}

func newDatabaseSwitch(t *testing.T, target string) *databaseSwitch {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &databaseSwitch{target: target, listener: listener}
	t.Cleanup(s.stop)
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				client.Close()
				continue
			}
			s.mu.Lock()
			s.open = append(s.open, client, server)
			s.mu.Unlock()
			for _, pair := range [][2]net.Conn{{client, server}, {server, client}} {
				go func() {
					_, _ = io.Copy(pair[0], pair[1])
					pair[0].Close()
				}()
			}
		}
	}()
	return s
}

func (s *databaseSwitch) stop() {
	s.listener.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.open {
		conn.Close()
	}
}

// holdRequestPool fills the ten request connections with reads that wait for
// a table lock and returns once PostgreSQL reports all of them waiting.
func holdRequestPool(t *testing.T, h apiHarness, f *orgtest.Fixture) (release func()) {
	t.Helper()
	tx, err := f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE directory_stations IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	for i := range 10 {
		readers.Go(func() {
			resp, err := http.Get(fmt.Sprintf("%s/v1/stations/c0000000-0000-4000-8000-0000000000%02d", h.base, i))
			if err == nil {
				resp.Body.Close()
			}
		})
	}
	release = sync.OnceFunc(func() {
		_ = tx.Rollback(t.Context())
		readers.Wait()
	})
	t.Cleanup(release)
	for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var waiting int
		if err := f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 10 {
			return release
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of 10 connections are waiting", waiting)
		}
	}
}

func TestReadinessMeasuresTheDatabaseNotTheRequestQueue(t *testing.T) {
	f := orgtest.New(t)
	dsn, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	database := newDatabaseSwitch(t, dsn.Host)
	dsn.Host = database.listener.Addr().String()
	h, _ := startAPIProcess(t, dsn.String())
	h.call(h.req("GET", "/health/ready", nil), 200)

	release := holdRequestPool(t, h, f)
	// Past the shared one-second verdict, so this probe asks the database.
	time.Sleep(1100 * time.Millisecond)
	started := time.Now()
	h.call(h.req("GET", "/health/ready", nil), 200)
	if took := time.Since(started); took >= 2*time.Second {
		t.Fatalf("readiness took %v, longer than the probe waits", took)
	}
	release()

	database.stop()
	time.Sleep(1100 * time.Millisecond)
	started = time.Now()
	h.call(h.req("GET", "/health/ready", nil), 503)
	if took := time.Since(started); took >= 2*time.Second {
		t.Fatalf("a stopped database took %v to report", took)
	}
}
