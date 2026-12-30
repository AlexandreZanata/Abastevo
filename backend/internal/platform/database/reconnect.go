package database

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

var errRecovering = errors.New("database: retry after recovery")

// Keyed by the actual pool, so health, worker and request budgets stay
// independent. Only pools opened here participate and Close removes them.
var recoveries sync.Map

type recovery struct {
	slots           chan struct{}
	recoveringUntil atomic.Int64
	mu              sync.Mutex
	next            time.Time
	failures        int
	probing         bool
	active          map[kernel.OrgID]int
}

func newRecovery() *recovery {
	return &recovery{slots: make(chan struct{}, 2), active: make(map[kernel.OrgID]int)}
}

// before is invoked on a copy of the connection config. The corresponding
// ConnectEnd is guaranteed by pgx on every dial outcome, including failure.
func (g *recovery) before(ctx context.Context, cfg *pgx.ConnConfig) error {
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	g.mu.Lock()
	cooling := g.probing || time.Now().Before(g.next)
	if !cooling && g.failures > 0 {
		g.probing = true
	}
	g.mu.Unlock()
	if cooling {
		<-g.slots
		return errRecovering
	}
	cfg.Tracer = connectProbe{gate: g}
	return nil
}

type connectProbe struct {
	requestTracer
	gate *recovery
}

func (connectProbe) TraceConnectStart(ctx context.Context, _ pgx.TraceConnectStartData) context.Context {
	return ctx
}
func (p connectProbe) TraceConnectEnd(_ context.Context, data pgx.TraceConnectEndData) {
	g := p.gate
	g.mu.Lock()
	g.probing = false
	if data.Err == nil {
		g.next = time.Time{}
		g.failures = 0
	} else if now := time.Now(); !now.Before(g.next) {
		// A first failed pair shares one cooldown. Jitter keeps separate
		// processes from hitting a restarting server at the same instant.
		delay := 100 * time.Millisecond << min(g.failures, 4)
		g.next = now.Add(delay + rand.N(delay/2))
		g.recoveringUntil.Store(now.Add(10 * time.Second).UnixNano())
		g.failures++
	}
	g.mu.Unlock()
	<-g.slots
}

// enter admits at most two concurrent scoped transactions per organization
// during recovery. It receives only validated scopes and forgets each key
// as the final transaction exits. Normal service does not take this lock.
func (g *recovery) enter(id kernel.OrgID) (func(), bool) {
	if g.recoveringUntil.Load() <= time.Now().UnixNano() {
		return nil, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active[id] >= 2 {
		return nil, false
	}
	g.active[id]++
	return func() {
		g.mu.Lock()
		g.active[id]--
		if g.active[id] == 0 {
			delete(g.active, id)
		}
		g.mu.Unlock()
	}, true
}
