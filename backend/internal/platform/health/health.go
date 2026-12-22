// Package health separates process liveness from dependency readiness.
//
//   - Live answers whether the process event loop runs; it never touches
//     dependencies, so a DB outage cannot cause restart loops.
//   - Ready runs injected checks (DB/schema compatibility, admission) within
//     one shared timeout and fails closed. One verdict answers every caller
//     for DefaultCacheTTL and concurrent callers join the probe in flight,
//     so an unauthenticated probe storm costs at most one dependency check
//     per window instead of one per request.
//
// Both endpoints return a minimal {"status":...} envelope with no-store
// semantics. Check internals (errors, DSNs, versions) are never serialized;
// failures are logged with the check name and a stable code only.
package health

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// DefaultTimeout bounds one whole round of readiness checks when the caller
// passes none. It stays below the 2 s the orchestrator waits for the answer.
const DefaultTimeout = 1500 * time.Millisecond

// DefaultCacheTTL is how long one readiness verdict answers every caller.
// A dependency outage reaches the readiness response at most this long
// after the last good verdict, plus the timeout of the round. One second
// stays inside the orchestrator probe period (3s) while bounding a probe
// storm to one round of dependency checks per second.
const DefaultCacheTTL = time.Second

// Check is a named readiness probe injected by the composition root.
// The database/schema probe lands with the pool in P01-T09.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// probe is one shared readiness evaluation. failed names the first failing
// check, or is empty when every check passed; it is written before done
// closes.
type probe struct {
	done   chan struct{}
	failed string
}

// Handler serves liveness and readiness.
type Handler struct {
	logger  *telemetry.Logger
	timeout time.Duration
	checks  []Check
	ttl     time.Duration
	now     func() time.Time

	mu       sync.Mutex
	last     *probe
	expires  time.Time
	inflight *probe
	waiters  atomic.Int32
}

// New builds a Handler. A non-positive timeout selects DefaultTimeout.
// Readiness verdicts are shared for DefaultCacheTTL.
func New(logger *telemetry.Logger, timeout time.Duration, checks ...Check) (*Handler, error) {
	if logger == nil {
		return nil, fmt.Errorf("health: logger is required")
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Handler{logger: logger, timeout: timeout, checks: checks, ttl: DefaultCacheTTL, now: time.Now}, nil
}

// Live reports process liveness without touching dependencies.
func (h *Handler) Live(w http.ResponseWriter, r *http.Request) {
	writeStatus(w, http.StatusOK, "ok")
}

// Ready reports dependency readiness; any failing or slow check yields 503.
func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	if failed, ok := h.verdict(r.Context()); !ok || failed != "" {
		writeStatus(w, http.StatusServiceUnavailable, "not_ready")
		return
	}
	writeStatus(w, http.StatusOK, "ready")
}

// verdict returns the cached result while it is fresh, otherwise joins or
// starts the single in-flight probe. The probe runs detached from any one
// request, so a disconnecting caller neither cancels nor fails it for the
// others. ok is false when the caller gave up before the probe finished.
func (h *Handler) verdict(ctx context.Context) (failed string, ok bool) {
	h.mu.Lock()
	if h.last != nil && h.now().Before(h.expires) {
		failed = h.last.failed
		h.mu.Unlock()
		return failed, true
	}
	p := h.inflight
	if p == nil {
		p = &probe{done: make(chan struct{})}
		h.inflight = p
		go h.run(context.WithoutCancel(ctx), p)
	}
	h.waiters.Add(1)
	h.mu.Unlock()
	defer h.waiters.Add(-1)
	select {
	case <-p.done:
		return p.failed, true
	case <-ctx.Done():
		return "", false
	}
}

// run evaluates every check in order and publishes the verdict. A panicking
// check fails closed under its own name instead of crashing the process.
func (h *Handler) run(ctx context.Context, p *probe) {
	defer func() {
		_ = recover()
		h.mu.Lock()
		h.last, h.expires, h.inflight = p, h.now().Add(h.ttl), nil
		h.mu.Unlock()
		close(p.done)
	}()
	round, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	for _, check := range h.checks {
		p.failed = check.Name
		if err := check.Fn(round); err != nil {
			h.logger.Warn(ctx, "health.not_ready", "readiness check failed",
				// Name only: error text may carry connection internals.
				slog.String("check", check.Name),
			)
			return
		}
	}
	p.failed = ""
}

// waiting reports how many Ready calls are blocked on the probe in flight.
func (h *Handler) waiting() int {
	return int(h.waiters.Load())
}

func writeStatus(w http.ResponseWriter, status int, value string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": value})
}
