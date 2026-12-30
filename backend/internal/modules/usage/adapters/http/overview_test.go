package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
	"github.com/go-chi/chi/v5"
)

func overviewTime() time.Time { return time.Date(2026, 12, 19, 2, 59, 0, 0, time.UTC) }

type overviewSource struct {
	store
	summaryError error
}

func (s overviewSource) Summary(context.Context, string, string) (application.Overview, map[string]int64, error) {
	return application.Overview{Health: application.Health{Database: true}, Accounts: 3, LastPlay: "2026-12-17"}, map[string]int64{"2026-12-17": 0}, s.summaryError
}

func TestOverviewReportLimitsMethodsHeadersAndNoRawErrors(t *testing.T) {
	for _, tt := range []struct {
		method, query string
		source        overviewSource
		code, size    int
	}{
		{"GET", "", overviewSource{}, 200, 30}, {"GET", "?days=2", overviewSource{}, 200, 2},
		{"GET", "?days=1", overviewSource{}, 200, 1}, {"GET", "?days=400", overviewSource{}, 200, 400},
		{"POST", "", overviewSource{}, 405, 0},
		{"GET", "?days=0", overviewSource{}, 400, 0}, {"GET", "?days=401", overviewSource{}, 400, 0},
		{"GET", "?days=-1", overviewSource{}, 400, 0}, {"GET", "?days=", overviewSource{}, 400, 0},
		{"GET", "?days=1.5", overviewSource{}, 400, 0}, {"GET", "?days=7&days=7", overviewSource{}, 400, 0},
		{"GET", "?days=2", overviewSource{summaryError: errors.New("synthetic private database error")}, 503, 0},
		{"GET", "?days=2", overviewSource{store: store{fail: errors.New("synthetic private count error")}}, 503, 0},
	} {
		r := chi.NewRouter()
		r.Get(OwnerOverviewPath, Overview(application.Dashboard{Store: tt.source, Now: overviewTime, Schema: func(context.Context) bool { return true }}))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tt.method, OwnerOverviewPath+tt.query, nil))
		if w.Code != tt.code || strings.Contains(w.Body.String(), "synthetic") {
			t.Fatalf("%s %s: %d", tt.method, tt.query, w.Code)
		}
		if tt.code == 405 {
			continue
		}
		if w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("unsafe report headers: %v", w.Header())
		}
		if tt.code != 200 {
			code := "usage.invalid"
			if tt.code == 503 {
				code = "usage.unavailable"
			}
			if !strings.Contains(w.Body.String(), code) {
				t.Fatalf("wrong error body %s", w.Body)
			}
			continue
		}
		var v application.Overview
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.Days) != tt.size || v.Days[0].Day != "2026-12-18" || v.Accounts != 3 || !v.Health.Schema || !v.GeneratedAt.Equal(overviewTime()) {
			t.Fatalf("%s bad report: %v", tt.query, err)
		}
		if !strings.Contains(w.Body.String(), `"play_installs":null`) || (tt.size > 1 && !strings.Contains(w.Body.String(), `"play_installs":0`)) {
			t.Fatal("unknown and zero installs must remain distinct")
		}
	}
}

func TestOverviewBehindAdminFenceAndSession(t *testing.T) {
	for _, tt := range []struct {
		peer   string
		status int
	}{{"192.0.2.9", 401}, {"198.51.100.42", 404}} {
		guard := admin.Handler{AllowedCIDRs: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, ClientIP: func(*http.Request) (string, error) { return tt.peer, nil }}
		r := chi.NewRouter()
		r.With(guard.AdminMiddleware()...).Get(OwnerOverviewPath, Overview(application.Dashboard{Store: overviewSource{}, Now: overviewTime}))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", OwnerOverviewPath, nil))
		if w.Code != tt.status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" || w.Header().Get("Referrer-Policy") != "no-referrer" || strings.Contains(w.Body.String(), "accounts_total") {
			t.Fatalf("missing admin fence: %d %v %s", w.Code, w.Header(), w.Body)
		}
	}
}

type savedTraffic struct {
	store
	counts map[application.Key]int64
}

func (s *savedTraffic) Add(_ context.Context, counts map[application.Key]int64, _ string) error {
	s.counts = counts
	return nil
}

func testTraffic(region func(*http.Request) string) (Traffic, *savedTraffic) {
	s := &savedTraffic{}
	return Traffic{Recorder: &application.Recorder{Store: s, Now: overviewTime}, Region: region}, s
}

func (s *savedTraffic) verify(t *testing.T, traffic Traffic, steps map[domain.Step]int64) {
	t.Helper()
	if err := traffic.Recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[application.Key]int64{}
	for k, v := range steps {
		want[application.Key{Day: "2026-12-18", Step: k}] = v
	}
	if !reflect.DeepEqual(s.counts, want) {
		t.Fatalf("stored counts = %v, want %v", s.counts, want)
	}
}

func TestTrafficWebStrictSameOriginBoundedPayloadsAndPrivacyOptOut(t *testing.T) {
	const origin = "https://abastevo.com.br"
	const visit = `{"event":"visit","page":"guide"}`
	const click = `{"event":"play_click","page":"home"}`
	lookups := 0
	traffic, stored := testTraffic(func(*http.Request) string { lookups++; return "MT" })
	r := chi.NewRouter()
	r.Use(traffic.Measure)
	r.Post("/v1/usage/web", traffic.Web)
	for _, tt := range []struct {
		body, origin, typ, query, extra string
		code                            int
	}{
		{visit, origin, "application/json; charset=utf-8", "", "", 204},
		{click, origin, "application/json", "", "", 204},
		{visit, origin, "application/json", "", "DNT", 204},
		{click, origin, "application/json", "", "Sec-GPC", 204},
		{visit, origin, "application/json", "", "Sec-GPC", 204},
		{visit, "", "application/json", "", "", 403},
		{visit, origin + ".invalid", "application/json", "", "", 403},
		{visit, origin, "application/json", "", "Origin", 403},
		{visit, origin, "text/plain", "", "", 400},
		{visit, origin, "bad type", "", "", 400},
		{visit, origin, "application/json", "?user=synthetic", "", 400},
		{visit + strings.Repeat(" ", 257), origin, "application/json", "", "", 400},
		{visit + visit, origin, "application/json", "", "", 400},
		{`{"event":"visit","page":"prices","url":"private"}`, origin, "application/json", "", "", 400},
		{`{"event":"visit","page":"guide","PAGE":"home"}`, origin, "application/json", "", "", 400},
		{`{"event":"purchase","page":"pauta"}`, origin, "application/json", "", "", 400},
		{`{"event":"visit","page":"private"}`, origin, "application/json", "", "", 400},
		{"null", origin, "application/json", "", "", 400},
	} {
		req := httptest.NewRequest("POST", "/v1/usage/web"+tt.query, strings.NewReader(tt.body))
		if tt.origin != "" {
			req.Header.Set("Origin", tt.origin)
		}
		req.Header.Set("Content-Type", tt.typ)
		req.Header.Set("Cookie", "session=synthetic-test")
		req.Header.Set("Referer", origin+"/private")
		if tt.extra != "" {
			req.Header.Add(tt.extra, "1")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tt.code || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || len(w.Header().Values("Set-Cookie")) > 0 {
			t.Errorf("web event %+v got %d %v %s", tt, w.Code, w.Header(), w.Body)
		}
	}
	if lookups != 1 {
		t.Fatalf("region looked up for refused event, opt-out or click: %d", lookups)
	}
	stored.verify(t, traffic, map[domain.Step]int64{"visit:guide": 1, "visits:MT": 1, "play_click:home": 1})
}

func TestTrafficMeasurePreservesResponsesAndExcludesAdminAndProviderCallbacks(t *testing.T) {
	traffic, stored := testTraffic(func(r *http.Request) string {
		if r.Header.Get("DNT") != "" || r.Header.Get("Sec-GPC") != "" {
			t.Error("region lookup despite privacy signal")
		}
		if r.Method == "GET" {
			return "private-city"
		}
		return "SP"
	})
	r := chi.NewRouter()
	r.Use(traffic.Measure)
	handler := func(w http.ResponseWriter, r *http.Request) {
		status := 200
		switch r.URL.Query().Get("test") {
		case "bad":
			status = 400
		case "failure":
			status = 502
		case "created":
			status = 201
		}
		w.Header().Set("X-Result", "ok")
		w.WriteHeader(status)
		_, _ = w.Write([]byte("payload"))
	}
	for _, path := range []string{"/v1/pauta/checkout", "/v1/pauta/edition", OwnerOverviewPath, "/v1/pauta/webhook", "/v1/payments/stripe/webhook", "/v1/payments/asaas/webhook", "/v1/premium/ad-rewards/verify", "/v1/premium/provider-notifications", "/health/ready", "/metrics", "/v1/stations/{id}"} {
		r.HandleFunc(path, handler)
	}
	for _, tt := range []struct {
		method, path, privacy string
		status                int
	}{
		{"POST", "/v1/pauta/checkout?test=created", "", 201},
		{"POST", "/v1/pauta/checkout?test=bad", "", 400},
		{"POST", "/v1/pauta/edition", "", 200},
		{"POST", "/v1/pauta/edition?test=failure", "", 502},
		{"GET", "/v1/pauta/edition", "", 200},
		{"GET", "/v1/stations/private?test=failure", "", 502},
		{"POST", "/v1/stations/private", "Sec-GPC", 200},
		{"GET", OwnerOverviewPath + "?test=failure", "", 502},
		{"POST", "/v1/pauta/webhook", "", 200},
		{"POST", "/v1/payments/stripe/webhook", "", 200},
		{"POST", "/v1/payments/asaas/webhook", "", 200},
		{"POST", "/v1/premium/provider-notifications", "", 200},
		{"GET", "/v1/premium/ad-rewards/verify", "", 200},
		{"GET", "/health/ready?test=failure", "", 502},
		{"GET", "/metrics", "", 200},
	} {
		req := httptest.NewRequest(tt.method, tt.path, nil)
		if tt.privacy != "" {
			req.Header.Set(tt.privacy, "1")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tt.status || w.Body.String() != "payload" || w.Header().Get("X-Result") != "ok" {
			t.Fatalf("middleware changed %s", tt.path)
		}
	}
	req := httptest.NewRequest("POST", "/v1/accounts", nil)
	traffic.AccountCreated(req)
	req.Header.Set("DNT", "1")
	traffic.AccountCreated(req)
	stored.verify(t, traffic, map[domain.Step]int64{"requests:SP": 4, "requests:unknown": 3, "errors_5xx": 2, "editions": 1, "checkouts": 1, "accounts:unknown": 1, "accounts:SP": 1})
}

func TestTrafficConcurrentVisitsKeepOnlyAggregates(t *testing.T) {
	traffic, stored := testTraffic(nil)
	r := chi.NewRouter()
	r.Post("/v1/usage/web", traffic.Web)
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "/v1/usage/web", strings.NewReader(`{"event":"visit","page":"prices"}`))
			req.Header.Set("Origin", "https://abastevo.com.br")
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != 204 {
				t.Errorf("status = %d", w.Code)
			}
		})
	}
	wg.Wait()
	stored.verify(t, traffic, map[domain.Step]int64{"visit:prices": 64, "visits:unknown": 64})
}

func TestWebOriginRefusalsCountOnlyFixedReasonsConcurrently(t *testing.T) {
	const origin = "https://abastevo.com.br"
	const visit = `{"event":"visit","page":"guide"}`
	traffic, stored := testTraffic(func(*http.Request) string {
		t.Error("unexpected region lookup")
		return "MT"
	})
	reg := metrics.NewRegistry()
	if err := traffic.ObserveOriginRefusals(reg); err != nil {
		t.Fatal(err)
	}
	conflict := metrics.NewRegistry()
	if _, err := conflict.Counter("web_origin_refused_total", "Conflicting registration.", "wrong"); err != nil {
		t.Fatal(err)
	}
	if err := traffic.ObserveOriginRefusals(conflict); !errors.Is(err, metrics.ErrBadName) {
		t.Fatalf("conflicting labels: %v", err)
	}

	post := func(origins []string, body string, want int) {
		r := httptest.NewRequest("POST", "/v1/usage/web", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		for _, v := range origins {
			r.Header.Add("Origin", v)
		}
		w := httptest.NewRecorder()
		traffic.Web(w, r)
		if w.Code != want || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("response %d %v %q, want empty %d with no-store", w.Code, w.Header(), w.Body, want)
		}
	}

	post([]string{origin}, "{}", 400)
	post([]string{origin}, `{"event":"play_click","page":"home"}`, 204)
	post(nil, visit, 403)
	post([]string{origin, origin}, visit, 403)
	post([]string{"null", origin}, visit, 403)
	for range 3 {
		post([]string{"null"}, visit, 403)
	}
	post([]string{""}, visit, 403)
	post([]string{origin + ", " + origin}, visit, 403)
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			post([]string{fmt.Sprintf("https://preview-%d.example.invalid", i)}, visit, 403)
		})
	}
	wg.Wait()
	stored.verify(t, traffic, map[domain.Step]int64{"play_click:home": 1})
	var samples []string
	for line := range strings.Lines(reg.Expose()) {
		if !strings.HasPrefix(line, "#") {
			samples = append(samples, strings.TrimSpace(line))
		}
	}
	slices.Sort(samples)
	want := []string{
		"metrics_dropped_total 0",
		`web_origin_refused_total{reason="missing"} 1`,
		`web_origin_refused_total{reason="multiple"} 2`,
		`web_origin_refused_total{reason="opaque"} 3`,
		`web_origin_refused_total{reason="other"} 34`,
	}
	if !slices.Equal(samples, want) {
		t.Fatalf("unexpected private samples: %q", samples)
	}
}

func crashForTest(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("cut") {
		panic(http.ErrAbortHandler)
	}
	if r.URL.Query().Has("half") {
		w.WriteHeader(http.StatusCreated)
	}
	panic("synthetic private value")
}

// B-BR-USAGE-07: people saw these errors, so the count has them. The order of
// the middlewares is that of the API.
func TestTrafficCountsRefusalsBeforeRoutingAndCrashes(t *testing.T) {
	traffic, stored := testTraffic(func(*http.Request) string { return "MT" })
	var log bytes.Buffer
	logger, err := telemetry.New(&log, "info", telemetry.RoleAPI)
	if err != nil {
		t.Fatal(err)
	}
	r := httpserver.NewRouter(logger)
	r.Use(traffic.Measure)
	r.Use(loadshed.New(map[string]int{"full": 0}, time.Millisecond, func(r *http.Request) string {
		if r.URL.Query().Has("busy") {
			return "full"
		}
		return ""
	}, nil).Middleware)
	for _, path := range []string{"/v1/stations", "/v1/stations/{station_id}", "/v1/pauta/checkout", "/v1/admin/x", "/v1/pauta/webhook", "/health/ready"} {
		r.HandleFunc(path, crashForTest)
	}
	serve := func(method, target string) (code int, cut bool) {
		w := httptest.NewRecorder()
		defer func() {
			// The server closes the connection on this value and on no other.
			if v := recover(); v != nil {
				if v != http.ErrAbortHandler {
					t.Errorf("%s %s: the server got the panic %v", method, target, v)
				}
				cut = true
			}
		}()
		r.ServeHTTP(w, httptest.NewRequest(method, target, nil))
		return w.Code, false
	}
	want := func(method, target string, code int) {
		t.Helper()
		if got, cut := serve(method, target); got != code || cut {
			t.Errorf("%s %s = %d (cut %v), want %d", method, target, got, cut, code)
		}
	}

	want("GET", "/v1/stations?busy", 503)
	want("GET", "/v1/stations/private-station", 500)
	// Not of the public API, before routing or after it.
	for _, path := range []string{"/v1/admin/x", "/v1/pauta/webhook", "/health/ready"} {
		want("GET", path+"?busy", 503)
		want("GET", path, 500)
	}
	want("POST", "/v1/usage/web?busy", 503)
	want("GET", "/v1/nothing-here", 404)
	stored.verify(t, traffic, map[domain.Step]int64{"requests:MT": 2, "errors_5xx": 2})

	// The connection was cut on purpose: nothing was answered.
	if _, cut := serve("GET", "/v1/stations?cut"); !cut {
		t.Error("the cut did not reach the server")
	}
	// Half of a good answer left before the crash: a request, neither a 5xx nor a checkout.
	if _, cut := serve("POST", "/v1/pauta/checkout?half"); !cut {
		t.Error("half an answer passed for a whole one")
	}
	stored.verify(t, traffic, map[domain.Step]int64{"requests:MT": 1})

	// The log still names the handler that crashed, and never the value.
	if !strings.Contains(log.String(), "http.crashForTest overview_test.go:") || strings.Contains(log.String(), "synthetic private") {
		t.Errorf("wrong record of the crash: %s", log.String())
	}
}
