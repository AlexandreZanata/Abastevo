package metrics

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestLatencyPercentilesSeparateSlowDatabaseWithoutIdentifiers(t *testing.T) {
	r := NewRegistry()
	calls, _ := r.Counter("calls", "calls", "method", "route", "class")
	seconds, _ := r.Counter("seconds", "time", "method", "route", "class")
	router := chi.NewRouter()
	router.Use(Observe(r, calls, seconds))
	n := 0
	router.Get("/v1/orgs/{org}/tracking/{trip}", func(w http.ResponseWriter, r *http.Request) {
		n++
		timing := Timing(r.Context())
		timing.Add(Acquire, time.Millisecond)
		elapsed := 3 * time.Millisecond
		if n > 94 {
			elapsed = 200 * time.Millisecond
		}
		if n == 100 {
			elapsed = 2 * time.Second
		}
		timing.Add(Query, elapsed)
		w.WriteHeader(200)
	})
	for i := range 100 {
		target := fmt.Sprintf("/v1/orgs/private-%d/tracking/secret?lat=hidden", i)
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil))
	}
	scrape := r.Expose()
	for _, match := range []string{
		"# TYPE http_stage_seconds histogram",
		`http_stage_seconds_bucket{family="tracking",stage="sql",le="0.1"} 94`,
		`http_stage_seconds_bucket{family="tracking",stage="sql",le="0.25"} 99`,
		`http_stage_seconds_bucket{family="tracking",stage="sql",le="2.5"} 100`,
		`http_stage_seconds_bucket{family="tracking",stage="acquire",le="0.001"} 100`,
		`http_stage_seconds_count{family="tracking",stage="total"} 100`,
		`http_stage_seconds_count{family="tracking",stage="response"} 100`,
	} {
		if !strings.Contains(scrape, match) {
			t.Errorf("missing %s", match)
		}
	}
	if strings.Contains(scrape, "private-") || strings.Contains(scrape, "secret") || strings.Contains(scrape, "hidden") {
		t.Fatal("raw request leaked")
	}
	if len(stageFamilies)*len(stageNames)*(len(latencyBounds)+3) > MaxSeriesPerMetric {
		t.Fatal("unbounded histogram")
	}
}
