package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
	helpdeskapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func workerDispatchers(queue *jobs.Queue, handlers map[string]jobs.Handler, nativeKinds ...string) ([]*jobs.Dispatcher, error) {
	// Fixed serial slots in this process: no per-job concurrency expansion.
	// payment-inbox retains its dedicated slot; native imports are excluded from general work.
	// A photo check has its own slot, so no long general job delays a photo.
	kinds := []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox", "verify-evidence"}
	// Account reconciliation can enqueue an erasure that waits for the
	// same deletion. Keep that wait off the general dispatcher.
	if _, registered := handlers["privacy-erasure"]; registered {
		kinds = append(kinds, "privacy-erasure")
	}
	fixedExcluded := []string{"quality-import", "quality-discovery", "quality-revalidate", "quality-recompute", "quality-sanctions-import", "quality-sanctions-discovery", "quality-enforcement-import", "quality-enforcement-discovery", "org-export-build", "org-export-cleanup", "org-document-safety"}
	excluded := append(append([]string(nil), kinds...), fixedExcluded...)
	excluded = append(excluded, nativeKinds...)
	// The export and the portal live on the disk of one server, behind their
	// own switches. A worker without the handler leaves the job to the worker
	// that has it: claiming it would end in a dead job after three attempts.
	for _, kind := range []string{enterprisejobs.BuildKind, enterprisejobs.ReconcileKind, enterprisejobs.RefreshKind} {
		if handlers[kind] == nil {
			excluded = append(excluded, kind)
		}
	}
	general := &jobs.Dispatcher{Queue: queue, Handlers: handlers, WorkerID: "worker-1-general", LeaseTTL: 5 * time.Minute, RetryDelay: time.Minute, ExcludedKinds: dedupeStrings(excluded)}
	dispatchers := []*jobs.Dispatcher{general}
	for _, kind := range kinds {
		if handler := handlers[kind]; handler == nil || handler.Kind() != kind {
			return nil, fmt.Errorf("worker: required handler unavailable: %s", kind)
		}
		dispatchers = append(dispatchers, &jobs.Dispatcher{Queue: queue, Handlers: handlers, WorkerID: "worker-1-" + kind, Kind: kind, LeaseTTL: 5 * time.Minute, RetryDelay: time.Minute})
	}
	seen := map[string]bool{}
	for _, kind := range nativeKinds {
		if !validNativeKind(kind) || seen[kind] {
			return nil, errors.New("worker: invalid native serial slot")
		}
		seen[kind] = true
		if h := handlers[kind]; h == nil || h.Kind() != kind {
			return nil, errors.New("worker: native handler unavailable")
		}
		dispatchers = append(dispatchers, &jobs.Dispatcher{Queue: queue, Handlers: handlers, WorkerID: "worker-1-" + kind, Kind: kind, LeaseTTL: 5 * time.Minute, RetryDelay: time.Minute})
	}
	budget := &memoryBudget{available: workerHeadroom}
	for _, d := range dispatchers {
		d.Admit = budget.admit
	}
	return dispatchers, nil
}

func validNativeKind(kind string) bool {
	switch kind {
	case "quality-import", "quality-discovery", "quality-revalidate", "quality-recompute",
		"quality-sanctions-import", "quality-sanctions-discovery",
		"quality-enforcement-import", "quality-enforcement-discovery",
		"enterprise-export-build", "enterprise-portal-refresh",
		"org-export-build", "org-export-cleanup", "org-document-safety",
		"alerts-evaluate", "alerts-dispatch",
		helpdeskapp.ProcessKind,
		sourcehealth.JobKind,
		officialjobs.HistoryImportKind:
		return true
	}
	return false
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// runDispatchers cancels and joins all fixed loops on the first exit. A real
// failure is preserved rather than hidden inside a sibling's cancellation.
func runDispatchers(ctx context.Context, dispatchers []*jobs.Dispatcher) error {
	if len(dispatchers) == 0 {
		return errors.New("worker: dispatchers required")
	}
	for _, d := range dispatchers {
		if d == nil {
			return errors.New("worker: nil dispatcher")
		}
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	listener := jobs.NewWakeListener(dispatchers)
	joined := make(chan struct{})
	go func() { defer close(joined); listener.Run(runCtx) }()
	defer func() { cancel(); <-joined }()
	results := make(chan error, len(dispatchers))
	for _, d := range dispatchers {
		go func(d *jobs.Dispatcher) { results <- d.Run(runCtx) }(d)
	}
	var failure error
	for range dispatchers {
		err := <-results
		if err != nil && !errors.Is(err, context.Canceled) && failure == nil {
			failure = err
		}
		if err == nil && ctx.Err() == nil && failure == nil {
			failure = errors.New("worker: dispatcher stopped unexpectedly")
		}
		cancel()
	}
	if failure != nil {
		return failure
	}
	return ctx.Err()
}
