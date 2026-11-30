package health

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// fakeClock is a manually advanced readiness clock.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func testLoggerB(b *testing.B, buf *bytes.Buffer) *telemetry.Logger {
	b.Helper()
	l, err := telemetry.New(buf, "info", telemetry.RoleAPI)
	if err != nil {
		b.Fatalf("telemetry.New: %v", err)
	}
	return l
}

func readyStatus(t *testing.T, h *Handler) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	return rec.Code
}

func cachedHandler(t *testing.T, clock *fakeClock, checks ...Check) *Handler {
	t.Helper()
	var logs bytes.Buffer
	h, err := New(testLogger(t, &logs), 0, checks...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.now = clock.Now
	return h
}

func TestReadyCachesSuccessWithinTTL(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	var calls atomic.Int32
	h := cachedHandler(t, clock, Check{Name: "db", Fn: func(context.Context) error {
		calls.Add(1)
		return nil
	}})
	for i := 0; i < 50; i++ {
		if got := readyStatus(t, h); got != http.StatusOK {
			t.Fatalf("call %d status = %d, want 200", i, got)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("checks ran %d times within one TTL, want 1", got)
	}
	clock.advance(DefaultCacheTTL)
	if got := readyStatus(t, h); got != http.StatusOK {
		t.Fatalf("status after TTL = %d, want 200", got)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("checks ran %d times after the TTL elapsed, want 2", got)
	}
}

func TestReadyFailurePropagatesAfterTTL(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	var down atomic.Bool
	h := cachedHandler(t, clock, Check{Name: "db", Fn: func(context.Context) error {
		if down.Load() {
			return errors.New("connection refused")
		}
		return nil
	}})
	if got := readyStatus(t, h); got != http.StatusOK {
		t.Fatalf("healthy status = %d, want 200", got)
	}
	down.Store(true)
	// The cached verdict may lag the outage by less than one TTL...
	clock.advance(DefaultCacheTTL - time.Millisecond)
	if got := readyStatus(t, h); got != http.StatusOK {
		t.Fatalf("status inside TTL = %d, want cached 200", got)
	}
	// ...and never longer: the next probe after the TTL reports the outage.
	clock.advance(time.Millisecond)
	if got := readyStatus(t, h); got != http.StatusServiceUnavailable {
		t.Fatalf("status after TTL = %d, want 503", got)
	}
	if DefaultCacheTTL > 2*time.Second {
		t.Fatalf("DefaultCacheTTL %v delays outage detection beyond 2s", DefaultCacheTTL)
	}
	// Recovery is observed the same way.
	down.Store(false)
	clock.advance(DefaultCacheTTL)
	if got := readyStatus(t, h); got != http.StatusOK {
		t.Fatalf("status after recovery = %d, want 200", got)
	}
}

func TestReadyConcurrentCallersShareOneCheck(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	var calls atomic.Int32
	release := make(chan struct{})
	h := cachedHandler(t, clock, Check{Name: "schema", Fn: func(ctx context.Context) error {
		calls.Add(1)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	// Without a cache window only the in-flight probe can be shared, so a
	// single check proves that concurrent callers coalesce.
	h.ttl = 0
	const callers = 64
	codes := make(chan int, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- readyStatus(t, h)
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for h.waiting() < callers {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d callers joined the probe", h.waiting(), callers)
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusOK {
			t.Fatalf("concurrent caller status = %d, want 200", code)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("%d concurrent callers ran the check %d times, want 1", callers, got)
	}
}

func TestReadyAbandonedCallerDoesNotPoisonVerdict(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	release := make(chan struct{})
	h := cachedHandler(t, clock, Check{Name: "db", Fn: func(ctx context.Context) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() {
		rec := httptest.NewRecorder()
		h.Ready(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil).WithContext(ctx))
		done <- rec.Code
	}()
	deadline := time.Now().Add(2 * time.Second)
	for h.waiting() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	// The probe client disconnects; the shared check keeps running.
	cancel()
	if code := <-done; code != http.StatusServiceUnavailable {
		t.Fatalf("abandoned caller status = %d, want 503", code)
	}
	close(release)
	deadline = time.Now().Add(2 * time.Second)
	for readyStatus(t, h) != http.StatusOK {
		if time.Now().After(deadline) {
			t.Fatal("a cancelled caller cached a failing verdict")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestReadyPanickingCheckFailsClosed(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	h := cachedHandler(t, clock, Check{Name: "db", Fn: func(context.Context) error {
		panic("driver bug")
	}})
	if got := readyStatus(t, h); got != http.StatusServiceUnavailable {
		t.Fatalf("panicking check status = %d, want 503", got)
	}
}

// BenchmarkReady compares a probe storm with and without the shared
// verdict. checks/op reports how many dependency checks one request costs.
func BenchmarkReady(b *testing.B) {
	for _, tc := range []struct {
		name string
		ttl  time.Duration
	}{{"uncached", 0}, {"cached", DefaultCacheTTL}} {
		b.Run(tc.name, func(b *testing.B) {
			var logs bytes.Buffer
			var calls atomic.Int64
			h, err := New(testLoggerB(b, &logs), 0, Check{Name: "db", Fn: func(context.Context) error {
				calls.Add(1)
				return nil
			}})
			if err != nil {
				b.Fatal(err)
			}
			h.ttl = tc.ttl
			req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				h.Ready(httptest.NewRecorder(), req)
			}
			b.ReportMetric(float64(calls.Load())/float64(b.N), "checks/op")
		})
	}
}
