package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestObserveCountsTemplateLabels(t *testing.T) {
	reg := NewRegistry()
	reqs, err := reg.Counter("http_requests_total", "h", "method", "route", "class")
	if err != nil {
		t.Fatal(err)
	}
	secs, err := reg.Counter("http_request_seconds_total", "h", "method", "route", "class")
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(Observe(reg, reqs, secs))
	r.Get("/v1/stations/{station_id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/v1/boom", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	if _, err := http.Get(srv.URL + "/v1/stations/45d0e8bc-01b1-441e-9b28-f8c16df7cb35"); err != nil {
		t.Fatal(err)
	}
	if _, err := http.Get(srv.URL + "/v1/boom"); err != nil {
		t.Fatal(err)
	}
	if _, err := http.Get(srv.URL + "/nope"); err != nil {
		t.Fatal(err)
	}
	out := reg.Expose()
	for _, want := range []string{
		`http_requests_total{class="2xx",method="GET",route="/v1/stations/{station_id}"} 1`,
		`http_requests_total{class="5xx",method="GET",route="/v1/boom"} 1`,
		`http_requests_total{class="4xx",method="GET",route="unmatched"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	// Raw identifiers must never become label values: only the
	// template travels.
	if strings.Contains(out, "45d0e8bc") {
		t.Error("raw station ID leaked into labels")
	}
}

func TestObserveHandsTheTemplateAndStatusToEachHook(t *testing.T) {
	reg := NewRegistry()
	reqs, _ := reg.Counter("http_requests_total", "h", "method", "route", "class")
	secs, _ := reg.Counter("http_request_seconds_total", "h", "method", "route", "class")
	type seen struct {
		method, route string
		status        int
	}
	var got []seen
	r := chi.NewRouter()
	r.Use(Observe(reg, reqs, secs, func(method, route string, status int) {
		got = append(got, seen{method, route, status})
	}))
	r.Get("/v1/stations/{station_id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("{}"))
	})
	r.Post("/v1/premium/status", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/v1/stations/45d0e8bc-01b1-441e-9b28-f8c16df7cb35", nil),
		httptest.NewRequest(http.MethodPost, "/v1/premium/status", nil),
		httptest.NewRequest(http.MethodGet, "/nope", nil),
	} {
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
	want := []seen{
		{"GET", "/v1/stations/{station_id}", 200},
		{"POST", "/v1/premium/status", 401},
		{"GET", "unmatched", 404},
	}
	if len(got) != len(want) {
		t.Fatalf("hook calls = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A crashed handler is the most important 5xx to count.
func TestObserveCountsACrash(t *testing.T) {
	reg := NewRegistry()
	reqs, _ := reg.Counter("http_requests_total", "h", "method", "route", "class")
	secs, _ := reg.Counter("http_request_seconds_total", "h", "method", "route", "class")
	r := chi.NewRouter()
	r.Use(Observe(reg, reqs, secs))
	r.Get("/v1/crash", func(http.ResponseWriter, *http.Request) { panic("boom") })
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the crash was swallowed")
			}
		}()
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/crash", nil))
	}()
	if out := reg.Expose(); !strings.Contains(out, `http_requests_total{class="5xx",method="GET",route="/v1/crash"} 1`) {
		t.Errorf("the crash is not counted:\n%s", out)
	}
}

func TestAScrapedTotalIsACounter(t *testing.T) {
	reg := NewRegistry()
	if _, err := reg.CounterFunc("waits_total", "h", func() float64 { return 7 }); err != nil {
		t.Fatal(err)
	}
	if out := reg.Expose(); !strings.Contains(out, "# TYPE waits_total counter\nwaits_total 7\n") {
		t.Errorf("%s", out)
	}
}
