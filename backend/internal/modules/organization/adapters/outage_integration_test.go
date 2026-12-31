//go:build integration

package adapters_test

import (
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Test-only TCP switch. Both ends must be loopback, and only connections of
// this test ever pass through it. Drop existing streams and refuse new ones
// without stopping the server or touching any other fixture.
type outageSwitch struct {
	listener net.Listener
	target   string
	blocked  atomic.Bool
	failed   atomic.Int64
	clients  sync.Map
}

func newOutageSwitch(t *testing.T, pool *pgxpool.Pool) (*outageSwitch, string) {
	t.Helper()
	cfg := pool.Config().ConnConfig
	if cfg.Host != "127.0.0.1" && cfg.Host != "localhost" {
		t.Fatal("loopback fixture required")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &outageSwitch{listener: listener, target: net.JoinHostPort("127.0.0.1", strconv.Itoa(int(cfg.Port)))}
	t.Cleanup(func() { _ = listener.Close(); p.drop() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			p.clients.Store(client, true)
			go p.forward(client)
		}
	}()
	local := url.URL{Scheme: "postgres", Host: listener.Addr().String(), User: url.UserPassword(cfg.User, cfg.Password), Path: "/" + cfg.Database, RawQuery: "sslmode=disable"}
	return p, local.String()
}

func (p *outageSwitch) drop() {
	p.blocked.Store(true)
	p.clients.Range(func(k, v any) bool { _ = k.(net.Conn).Close(); return true })
}
func (p *outageSwitch) forward(client net.Conn) {
	defer p.clients.Delete(client)
	defer client.Close()
	if p.blocked.Load() {
		p.failed.Add(1)
		return
	}
	target, err := net.DialTimeout("tcp4", p.target, time.Second)
	if err != nil {
		return
	}
	defer target.Close()
	go func() { _, _ = io.Copy(target, client); _ = target.Close() }()
	_, _ = io.Copy(client, target)
}

func TestFleetDatabaseInterruption(t *testing.T) {
	if os.Getenv("ANPFUEL_MEASURE_OUTAGE") != "1" {
		t.Skip("opt-in 30 second loopback outage")
	}
	first := newCapacityFleet(t, nil)
	second := newCapacityFleet(t, first)
	fleets := []*capacityFleet{first, second}
	for _, f := range fleets {
		f.grow(t, 1)
	}
	network, dsn := newOutageSwitch(t, first.x.f.Runtime)
	api, err := database.Open(t.Context(), dsn, database.RequestOptions())
	if err != nil {
		t.Fatal("open test API")
	}
	defer api.Close()
	worker, err := database.Open(t.Context(), dsn, database.DefaultOptions())
	if err != nil {
		t.Fatal("open test worker")
	}
	defer worker.Close()
	router, public := capacityRouter(t, fleets, api.Underlying())
	report := reportRecoveryFixture(t, first.x, worker.Underlying())
	for _, fleet := range fleets {
		c := fleet.clients[0]
		op := c.point(t)
		if err := sendPoint(router, c.request(t, op), op); err != nil {
			t.Fatal(err)
		}
	}
	if err := report(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code := readPublic(t.Context(), public); code != 200 {
		t.Fatal(code)
	}
	probes := map[string]func(context.Context) bool{
		"public": func(ctx context.Context) bool { return readPublic(ctx, public) == 200 },
		"pdf":    func(ctx context.Context) bool { return report(ctx) == nil },
		"panel": func(ctx context.Context) bool {
			items, status := first.readPanel(ctx, router)
			return status == 200 && len(items) > 0
		},
	}
	time.Sleep(3 * time.Second)
	var verify []func()
	for i, fleet := range fleets {
		c := fleet.clients[0]
		op := c.point(t)
		// Every attempt has its own proof. The immutable signed operation and
		// idempotency key are identical even when a 200 answer is lost.
		probes["gps-"+strconv.Itoa(i)] = func(ctx context.Context) bool {
			return sendPoint(router, c.request(t, op).WithContext(ctx), op) == nil
		}
		verify = append(verify, func() {
			if err := sendPoint(router, c.request(t, op), op); err != nil {
				t.Fatal("replay", err)
			}
			n := fleet.x.count(t, op)
			if n.segments != 1 || n.receipts != 1 || n.effects != 1 || n.audits != 1 {
				t.Fatalf("replay counts %+v", n)
			}
		})
	}
	network.drop()
	then := time.Now()
	var group sync.WaitGroup
	var refused atomic.Int64
	for _, probe := range probes {
		group.Go(func() {
			for time.Since(then) < 30*time.Second {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				if probe(ctx) {
					t.Error("operation succeeded during outage")
				}
				cancel()
				refused.Add(1)
				time.Sleep(500 * time.Millisecond)
			}
		})
	}
	group.Wait()
	restored := time.Now()
	network.blocked.Store(false)
	t.Logf("network cut=%v refused=%d dials=%d", restored.Sub(then), refused.Load(), network.failed.Load())
	if network.failed.Load() > 90 || network.failed.Load() == 0 {
		t.Error("dial attempts outside expected bound")
	}
	for name, probe := range probes {
		group.Go(func() {
			for retries := 0; time.Since(restored) < 15*time.Second; retries++ {
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				ok := probe(ctx)
				cancel()
				if ok {
					t.Logf("%s recovery=%v retries=%d", name, time.Since(restored), retries)
					return
				}
				time.Sleep(150 * time.Millisecond)
			}
			t.Error("did not recover", name)
		})
	}
	group.Wait()
	for _, check := range verify {
		check()
	}
}
