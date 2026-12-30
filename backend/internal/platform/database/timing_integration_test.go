//go:build integration

package database

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
)

func TestLatencySeparatesPoolAndQueryTime(t *testing.T) {
	opts := RequestOptions()
	opts.MinConns, opts.MaxConns = 1, 1
	pool, err := Open(t.Context(), testDSN(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	r := metrics.NewRegistry()
	n, _ := r.Counter("calls", "calls", "method", "route", "class")
	d, _ := r.Counter("seconds", "time", "method", "route", "class")
	run := func(path string, delay float64) {
		metrics.Observe(r, n, d)(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if _, err := pool.Underlying().Exec(req.Context(), "SELECT pg_sleep($1)", delay); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), "GET", path, nil))
	}
	held, err := pool.Underlying().Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(160*time.Millisecond, held.Release)
	run("/v1/community/feed", 0)
	run("/v1/stations", 0.16)
	scrape := r.Expose()
	for _, want := range []string{
		`family="stations",stage="sql",le="0.1"} 0`,
		`family="community",stage="acquire",le="0.1"} 0`,
		`family="stations",stage="acquire",le="0.1"} 1`,
		`family="community",stage="sql",le="0.1"} 1`,
	} {
		if !strings.Contains(scrape, want) {
			t.Error(want)
		}
	}
}
