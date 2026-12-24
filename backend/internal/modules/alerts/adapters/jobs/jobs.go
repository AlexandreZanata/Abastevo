// Package jobs adapts the alert evaluation and dispatch to the queue
// (B-BR-PR37). Each handler runs for a bounded time and records counts only:
// no account, rule, station or token identifier (B-BR-PR36).
package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	EvaluateKind = "alerts-evaluate"
	DispatchKind = "alerts-dispatch"
)

const (
	// RunBudget ends one run of either job.
	RunBudget = 20 * time.Second
	// PassInterval is the least time between the starts of two passes.
	PassInterval = 15 * time.Minute
	// dispatchBatch is the candidates read at once; each settles on its own.
	dispatchBatch = 25
)

// Evaluate walks the rules, one pass across as many runs as it needs. The
// position lives in the process, so a restart starts a new pass, which adds
// nothing twice. One serial dispatcher runs it, so it needs no lock.
type Evaluate struct {
	Enabled bool
	Store   application.ScanStore
	Now     func() time.Time
	Log     platform.Logger

	after   application.RuleCursor
	started time.Time
}

func (*Evaluate) Kind() string { return EvaluateKind }
func (*Evaluate) Version() int { return 1 }

func (h *Evaluate) Handle(ctx context.Context, _ platform.Job) error {
	if !h.Enabled {
		return nil
	}
	now := h.Now()
	if h.after == (application.RuleCursor{}) {
		if !h.started.IsZero() && now.Sub(h.started) < PassInterval {
			return nil
		}
		h.started = now
	}
	began := time.Now()
	got, err := h.Store.EvaluateDue(ctx, h.after, now, RunBudget)
	// A pass that read nothing has not started: the retry takes it again.
	if err != nil && h.after == (application.RuleCursor{}) && got.Next == h.after && !got.Done {
		h.started = time.Time{}
	}
	// A failed run keeps the rules it got past, so one broken rule never holds
	// the pass at the same place.
	if got.Next != (application.RuleCursor{}) || got.Done {
		h.after = got.Next
	}
	if got.Read > 0 {
		h.Log.Info(ctx, "alerts.evaluate-run", "price alert rules evaluated",
			slog.Int("rules_read", got.Read), slog.Int("rules_skipped", got.Skipped),
			slog.Int("candidates", got.Candidates), slog.Int("lapsed", got.Lapsed),
			slog.Int("failed", got.Failed), slog.Bool("pass_complete", got.Done),
			slog.Int64("duration_ms", time.Since(began).Milliseconds()))
	}
	return err
}

// Dispatch settles the due candidates until a batch comes back short. One that
// must wait gets a later due time, so the loop ends.
type Dispatch struct {
	Enabled bool
	Store   application.DispatchStore
	Now     func() time.Time
	Log     platform.Logger
}

func (Dispatch) Kind() string { return DispatchKind }
func (Dispatch) Version() int { return 1 }

func (h Dispatch) Handle(ctx context.Context, _ platform.Job) error {
	if !h.Enabled {
		return nil
	}
	began := time.Now()
	total := application.DispatchResult{}
	var err error
	for {
		var got application.DispatchResult
		// What was settled before a failure stays settled, so it is counted.
		got, err = h.Store.Dispatch(ctx, h.Now(), dispatchBatch)
		total.Dispatched += got.Dispatched
		total.Dropped += got.Dropped
		total.Skipped += got.Skipped
		if err != nil || got.Dispatched+got.Dropped+got.Skipped < dispatchBatch || time.Since(began) >= RunBudget {
			break
		}
	}
	if total != (application.DispatchResult{}) {
		h.Log.Info(ctx, "alerts.dispatch-run", "price alert candidates settled",
			slog.Int("dispatched", total.Dispatched), slog.Int("dropped", total.Dropped),
			slog.Int("deferred", total.Skipped), slog.Int64("duration_ms", time.Since(began).Milliseconds()))
	}
	return err
}
