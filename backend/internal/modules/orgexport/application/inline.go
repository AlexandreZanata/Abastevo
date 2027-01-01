package application

import (
	"context"
	"time"
)

// InlineCSVLimit is inclusive. A list packed in a ZIP is not a bare CSV.
const InlineCSVLimit int64 = 2000

// InlineEstimator must use the same scope, rights, cutoff and filters as the
// file. An unavailable estimate leaves the recorded job to the dispatcher.
type InlineEstimator interface {
	FitsInline(context.Context, ProduceInput, int64) (bool, error)
}

// InlineWorker shares one non-blocking slot across the HTTP service. The
// durable outbox remains the fallback, and both paths take the same fenced
// lease. The slot prevents a burst of downloads from occupying the API pool.
type InlineWorker struct {
	worker Worker
	slot   chan struct{}
}

func NewInlineWorker(w Worker) *InlineWorker {
	return &InlineWorker{worker: w, slot: make(chan struct{}, 1)}
}

// Try reports whether to refresh the requester's job view. Only the store
// can declare the file READY, including when the dispatcher won the race.
func (w *InlineWorker) Try(ctx context.Context, format Format, in ProduceInput) bool {
	estimator, ok := format.(InlineEstimator)
	if w == nil || !ok || format.MediaType() != "text/csv" || !w.worker.ready() {
		return false
	}
	select {
	case w.slot <- struct{}{}:
		defer func() { <-w.slot }()
	default:
		return false
	}
	estimate, cancel := context.WithTimeout(ctx, 2*time.Second)
	fits, err := estimator.FitsInline(estimate, in, InlineCSVLimit)
	cancel()
	if err != nil || !fits || ctx.Err() != nil {
		return false
	}
	bounded, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	// On a failed attempt, keep the original receipt. The outbox can
	// recover the same job even after an abandoned lease or a lost reply.
	return w.worker.Build(bounded, in.Scope, in.ExportID) == nil
}
