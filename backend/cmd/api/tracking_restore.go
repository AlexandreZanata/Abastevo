package main

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// A process with company routes keeps liveness and readiness reachable while
// a logical restore is checked. Direct clients cannot bypass that check.
type trackingRestore struct{ open atomic.Bool }

func (r *trackingRestore) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := req.URL.Path
		if r.open.Load() || path == "/health/live" || path == "/health/ready" {
			next.ServeHTTP(w, req)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "5")
		switch {
		case httpserver.IsFiscalMachinePath(path):
			httpserver.WriteFiscalFailure(w, http.StatusServiceUnavailable)
		case orgapi.IsOrganizationPath(path):
			orgapi.WriteError(w, req, orgapi.Unavailable)
		default:
			httpapi.WriteError(w, req, http.StatusServiceUnavailable, "service.unavailable", "service temporarily unavailable", nil)
		}
	})
}

var errTrackingRestorePending = errors.New("tracking recovery pending")

func (r *trackingRestore) ready(context.Context) error {
	if r.open.Load() {
		return nil
	}
	return errTrackingRestorePending
}

func (r *trackingRestore) run(ctx context.Context, restore func(context.Context) error, retry time.Duration, failed func()) {
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 10*time.Minute)
		err := restore(attempt)
		ok := err == nil && attempt.Err() == nil
		cancel()
		if ok {
			r.open.Store(true)
			return
		}
		if ctx.Err() != nil {
			return
		}
		failed()
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
			retry = min(2*retry, 30*time.Second)
		}
	}
}
