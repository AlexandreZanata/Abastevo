//go:build integration

package main

import (
	"context"
	"encoding/json"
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

type answer struct {
	status     int
	retryAfter string
	cache      string
	took       time.Duration
	err        error
}

// stuck locks a table and sends requests that need it. It returns once
// PostgreSQL reports the wanted number of them waiting for the lock; release
// ends the wait and yields every answer.
func stuck(t *testing.T, f *orgtest.Fixture, table string, count, waiting int, request func(int) *http.Request) (release func() []answer) {
	t.Helper()
	tx, err := f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE "+table+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	answers := make([]answer, count)
	var senders sync.WaitGroup
	for i := range answers {
		req := request(i)
		senders.Go(func() {
			started := time.Now()
			resp, err := http.DefaultClient.Do(req)
			answers[i] = answer{took: time.Since(started), err: err}
			if err == nil {
				answers[i].status, answers[i].retryAfter, answers[i].cache = resp.StatusCode, resp.Header.Get("Retry-After"), resp.Header.Get("Cache-Control")
				resp.Body.Close()
			}
		})
	}
	release = sync.OnceValue(func() []answer {
		_ = tx.Rollback(context.Background())
		senders.Wait()
		return answers
	})
	t.Cleanup(func() { release() })
	for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var held int
		if err := f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&held); err != nil {
			t.Fatal(err)
		}
		if held == waiting {
			return release
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d connections wait for the lock, want %d", held, waiting)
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

	// Signed requests have no room, so only they can still hold all ten.
	release := stuck(t, f, "identity_challenges", 10, 10, func(int) *http.Request {
		body, _ := json.Marshal(map[string]string{"fingerprint": newAPIKey(t).fp, "purpose": "REGISTER"})
		return h.req("POST", "/v1/identity/challenges", body)
	})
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

// Ten connections serve every reader. Reads that got stuck in one part of the
// product must leave room for the station screens and for signed requests, and
// must be told to come back instead of waiting until the connection is cut.
func TestStuckReadsAreRefusedAndLeaveRoomForTheRest(t *testing.T) {
	f := orgtest.New(t)
	h, _ := startAPIProcess(t, f.AdminDSN, "ANPFUEL_FORUM_ENABLED=true")
	release := stuck(t, f, "forum_posts", 30, 2, func(i int) *http.Request {
		return h.req("GET", fmt.Sprintf("/v1/forum/posts?limit=%d", i+1), nil)
	})

	for _, path := range []string{"/v1/stations/nearby?lat=-23.55&lon=-46.63&radius_m=3000", "/v1/stations?municipality_code=3550308", "/health/ready"} {
		started := time.Now()
		h.call(h.req("GET", path, nil), 200)
		if took := time.Since(started); took > 2*time.Second {
			t.Fatalf("%s took %v beside stuck forum reads", path, took)
		}
	}
	h.challenge(newAPIKey(t).fp, "REGISTER")

	time.Sleep(1500 * time.Millisecond)
	var served, refused int
	for _, got := range release() {
		switch got.status {
		case http.StatusOK:
			served++
		case http.StatusServiceUnavailable:
			refused++
			if got.retryAfter == "" || got.cache != "no-store" || got.took > 3*time.Second {
				t.Fatalf("refusal: %+v", got)
			}
		default:
			t.Fatalf("unexpected answer: %+v", got)
		}
	}
	if served != 2 || refused != 28 {
		t.Fatalf("served %d, refused %d of 30 stuck reads", served, refused)
	}
}
