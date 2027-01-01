package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// VAL-38. No request can reach restored data before the first successful
// pass, even by going straight to the API instead of through readiness.
func TestTrackingRestoreBlocksTrafficUntilRetentionSucceeds(t *testing.T) {
	var gate trackingRestore
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := gate.middleware(next)
	request := func(path string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want {
			t.Fatalf("%s returned %d, want %d", path, response.Code, want)
		}
		if want == 503 && (response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Retry-After") == "") {
			t.Fatal("blocked response is cacheable or offers no retry")
		}
	}
	if gate.ready(t.Context()) == nil {
		t.Fatal("ready before restoration check")
	}
	request("/health/live", 204)
	request("/v1/orgs/test/trips", 503)
	request("/v1/orgs/test/reports/exports/list", 503)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	calls, failures := 0, 0
	go func() {
		defer close(done)
		gate.run(t.Context(), func(ctx context.Context) error {
			calls++
			if calls == 1 {
				return errors.New("synthetic failure")
			}
			close(entered)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		}, time.Millisecond, func() { failures++ })
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no retry after the first failure")
	}
	if gate.ready(t.Context()) == nil {
		t.Fatal("ready during retry")
	}
	request("/v1/orgs/test/trips", 503)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("readiness did not recover")
	}
	if calls != 2 || failures != 1 || gate.ready(t.Context()) != nil {
		t.Fatal("did not stop at the first success", calls, failures)
	}
	request("/v1/orgs/test/trips", 204)
}

func TestCancelledTrackingRestoreCannotOpenTraffic(t *testing.T) {
	var gate trackingRestore
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	gate.run(ctx, func(context.Context) error { cancel(); return nil }, time.Hour, func() {})
	if gate.ready(t.Context()) == nil {
		t.Fatal("cancelled recovery opened traffic")
	}
}
