package modulehealth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// B-BR-MODULE-03, B-BR-MODULE-06: what counts as an answer, a failure, a refusal
// and a slow answer, by module and without the address.
func TestSamplerCounts(t *testing.T) {
	clock := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s := NewSampler([]Contract{{Module: "stations", Paths: []string{"/v1/stations"}}})
	s.now = func() time.Time { return clock }
	s.Patient = func(r *http.Request) bool { return r.Header.Get("Accept") == "text/event-stream" }
	router := chi.NewRouter()
	router.Use(s.Middleware)
	router.Get("/v1/stations/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch chi.URLParam(r, "id") {
		case "slow":
			clock = clock.Add(time.Second)
		case "missing":
			w.WriteHeader(http.StatusNotFound)
		case "broken":
			w.WriteHeader(http.StatusInternalServerError)
		case "panic":
			panic("synthetic")
		case "refused":
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusServiceUnavailable)
		case "down":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	router.Get("/v1/rentals", func(http.ResponseWriter, *http.Request) {})
	ask := func(path string, change ...func(*http.Request) *http.Request) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for _, one := range change {
			r = one(r)
		}
		defer func() { _ = recover() }()
		router.ServeHTTP(httptest.NewRecorder(), r)
	}
	for _, id := range []string{"good", "slow", "missing", "broken", "panic", "refused", "down"} {
		ask("/v1/stations/" + id)
	}
	ask("/v1/stations/slow", func(r *http.Request) *http.Request {
		r.Header.Set("Accept", "text/event-stream")
		return r
	})
	ask("/v1/stations/broken", func(r *http.Request) *http.Request {
		gone, cancel := context.WithCancel(r.Context())
		cancel()
		return r.WithContext(gone)
	})
	ask("/v1/rentals")
	ask("/nothing/here")

	if got, want := *s.counts["stations"], (sample{answered: 7, failed: 3, refused: 1, slow: 1}); got != want {
		t.Errorf("stations %+v, want %+v", got, want)
	}
	if got, want := *s.counts["rentals"], (sample{answered: 1}); got != want {
		t.Errorf("a new product %+v, want %+v", got, want)
	}
	if len(s.counts) != 2 {
		t.Errorf("counted %d modules, want 2: an address that does not exist is not a module", len(s.counts))
	}
}
