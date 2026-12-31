package main

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
)

// Fixed, anonymous, national reads. No arbitrary paths, query parameters,
// sessions, locations or outgoing network requests are accepted.
var startupPaths = [...]string{"/v1/forum/categories", "/v1/community/drivers/monthly", "/v1/community/drivers/ranking"}

type startupReads struct {
	next   http.Handler
	done   atomic.Bool
	failed func()
}

// Capture directly before the cache. Startup must not count as human traffic.
// All reads still traverse the cache policy, defence, limits and real handlers.
func (w *startupReads) capture(next http.Handler) http.Handler {
	w.next = next
	return next
}

func (w *startupReads) ready(context.Context) error {
	if !w.done.Load() {
		return errors.New("starting public boards")
	}
	return nil
}

func (w *startupReads) run(ctx context.Context, nearby func() error) {
	defer w.done.Store(true)
	// This work runs outside net/http's per-connection recovery boundary.
	defer func() {
		if recover() != nil && w.failed != nil {
			w.failed()
		}
	}()
	for nearby != nil && nearby() != nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	prepare, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	// The deadline releases readiness even if a handler does not return
	// promptly on cancellation. Only this single warmup can remain in flight.
	publish := context.AfterFunc(prepare, func() { w.done.Store(true) })
	defer publish()
	for _, path := range startupPaths {
		if prepare.Err() != nil {
			return
		}
		rc := chi.NewRouteContext()
		request, err := http.NewRequestWithContext(context.WithValue(prepare, chi.RouteCtxKey, rc), http.MethodGet, path, nil)
		if err != nil {
			return
		}
		request.RemoteAddr = "127.0.0.1:0"
		request.RequestURI = path
		w.next.ServeHTTP(discardBoard{header: http.Header{}}, request)
	}
}

type discardBoard struct{ header http.Header }

func (d discardBoard) Header() http.Header          { return d.header }
func (discardBoard) WriteHeader(int)                {}
func (discardBoard) Write(data []byte) (int, error) { return len(data), nil }
