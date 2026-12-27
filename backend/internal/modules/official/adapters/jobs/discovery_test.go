package jobs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type discoveryServer struct {
	mu       sync.Mutex
	bodies   map[string]string
	statuses map[string]int
	moved    map[string]string
	requests []string
}

func newDiscoveryServer(t *testing.T, bodies map[string]string, statuses map[string]int) (*discoveryServer, *httptest.Server) {
	t.Helper()
	s := &discoveryServer{bodies: bodies, statuses: statuses}
	srv := httptest.NewTLSServer(s)
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *discoveryServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.URL.Path)
	if target, ok := s.moved[r.URL.Path]; ok {
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	if code, ok := s.statuses[r.URL.Path]; ok {
		w.WriteHeader(code)
		return
	}
	body, ok := s.bodies[r.URL.Path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// A deliberately unreliable validator: content changes while the ETag
	// stays fixed, so only the content hash can detect the correction.
	w.Header().Set("ETag", `"fixed"`)
	_, _ = w.Write([]byte(body))
}

func (s *discoveryServer) set(path, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bodies == nil {
		s.bodies = map[string]string{}
	}
	s.bodies[path] = body
}

func (s *discoveryServer) redirect(path, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.moved = map[string]string{path: target}
}

func (s *discoveryServer) requested(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.requests {
		if got == path {
			return true
		}
	}
	return false
}

func discoveryFetcher(t *testing.T, raw string) *source.Fetcher {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	allow := []source.Entry{
		{ID: "detail", Host: u.Hostname(), PathPrefix: "/arquivos-lpc/", Kind: source.KindStationDetail, FileGlob: "revendas_lpc_*.xlsx", Ports: []int{port}},
		{ID: "summary", Host: u.Hostname(), PathPrefix: "/arquivos-lpc/", Kind: source.KindWeeklySummary, FileGlob: "resumo_semanal_lpc_*.xlsx", Ports: []int{port}},
		{ID: "page", Host: u.Hostname(), PathPrefix: "/", Kind: source.KindListing, Ports: []int{port}},
		{ID: "listed", Host: u.Hostname(), PathPrefix: "/arquivos-lpc/", Kind: source.KindListedWorkbook, FileGlob: "*.xlsx", Ports: []int{port}},
	}
	f := source.NewFetcher(allow)
	f.Timeout = 5 * time.Second
	f.InsecureTLS = true
	f.IPAllow = func(netip.Addr) bool { return true }
	return &f
}

func runDiscovery(t *testing.T, now time.Time, srv *httptest.Server) ([]ImportPayload, []string) {
	t.Helper()
	return runDiscoveryPayload(t, now, srv, "")
}

func runDiscoveryPayload(t *testing.T, now time.Time, srv *httptest.Server, payload string) ([]ImportPayload, []string) {
	t.Helper()
	var payloads []ImportPayload
	var keys []string
	d := Discovery{
		Fetch:       discoveryFetcher(t, srv.URL),
		ListingBase: srv.URL + "/arquivos-lpc/",
		Enqueue: func(_ context.Context, p ImportPayload, key string) (bool, error) {
			payloads = append(payloads, p)
			keys = append(keys, key)
			return false, nil
		},
		Now: func() time.Time { return now },
	}
	job := jobs.Job{}
	if payload != "" {
		job.Payload = []byte(payload)
	}
	if err := d.Handle(context.Background(), job); err != nil {
		t.Fatalf("discover: %v", err)
	}
	return payloads, keys
}

func TestWeekFileNames(t *testing.T) {
	got := weekFileNames(detailPattern, "2026-10-11", "2026-10-17")
	want := []string{
		"revendas_lpc_2026_10_11-2026_10_17.xlsx",
		"revendas_lpc_2026-10-11_2026-10-17.xlsx",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %v, want %v", got, want)
	}
}

func TestDiscoveryAcceptsCurrentFilenameVariant(t *testing.T) {
	const base = "/arquivos-lpc/2026/"
	detail := base + "revendas_lpc_2026_10_11-2026_10_17.xlsx"
	summary := base + "resumo_semanal_lpc_2026_10_11-2026_10_17.xlsx"
	server, srv := newDiscoveryServer(t, map[string]string{detail: "detail", summary: "summary"}, nil)
	payloads, _ := runDiscovery(t, time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC), srv)

	if len(payloads) != 1 {
		t.Fatalf("enqueued %d, want only the station workbook", len(payloads))
	}
	if p := payloads[0]; p.SourceURL != srv.URL+detail || p.SurveyStart != "2026-10-11" || p.SurveyEnd != "2026-10-17" {
		t.Errorf("payload = %+v", p)
	}
	legacy := base + "revendas_lpc_2026-10-11_2026-10-17.xlsx"
	if server.requested(legacy) {
		t.Error("legacy variant probed after the current variant succeeded")
	}
}

// The weekly summary is a municipal aggregate without station rows. The
// import job reads station workbooks only, so enqueueing the summary parked
// one dead anp-import job every week ("essential columns not found") and kept
// the jobs_dead alert permanently on. Discovery never probes it.
func TestDiscoveryNeverEnqueuesTheWeeklySummary(t *testing.T) {
	const base = "/arquivos-lpc/2026/"
	summaries := []string{
		base + "resumo_semanal_lpc_2026_10_11-2026_10_17.xlsx",
		base + "resumo_semanal_lpc_2026-10-11_2026-10-17.xlsx",
	}
	bodies := map[string]string{}
	for _, summary := range summaries {
		bodies[summary] = "summary"
	}
	server, srv := newDiscoveryServer(t, bodies, nil)
	payloads, _ := runDiscovery(t, time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC), srv)

	if len(payloads) != 0 {
		t.Fatalf("enqueued %+v, want nothing for a summary-only week", payloads)
	}
	for _, summary := range summaries {
		if server.requested(summary) {
			t.Errorf("probed summary %s", summary)
		}
	}
}

func TestDiscoveryContentHashDedupeAndCorrection(t *testing.T) {
	path := "/arquivos-lpc/2026/revendas_lpc_2026_10_11-2026_10_17.xlsx"
	server, srv := newDiscoveryServer(t, map[string]string{path: "v1"}, nil)
	now := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)

	_, first := runDiscovery(t, now, srv)
	_, second := runDiscovery(t, now, srv)
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("keys = %v / %v, want one detail job per run", first, second)
	}
	if first[0] != second[0] {
		t.Errorf("unchanged content keys differ: %q vs %q", first[0], second[0])
	}
	if !strings.Contains(first[0], ":sha256:") {
		t.Errorf("key = %q, want content hash", first[0])
	}

	server.set(path, "v2")
	_, corrected := runDiscovery(t, now, srv)
	if len(corrected) != 1 {
		t.Fatalf("corrected keys = %v, want one job", corrected)
	}
	if corrected[0] == first[0] {
		t.Errorf("replaced content reused key %q", corrected[0])
	}
}

func TestDiscoveryBoundsRecentCorrections(t *testing.T) {
	oldest := "/arquivos-lpc/2026/revendas_lpc_2026_09_20-2026_09_26.xlsx"
	tooOld := "/arquivos-lpc/2026/revendas_lpc_2026_09_13-2026_09_19.xlsx"
	server, srv := newDiscoveryServer(t, map[string]string{
		oldest: "oldest",
		tooOld: "too-old",
	}, nil)
	payloads, _ := runDiscoveryPayload(t, time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC), srv, `{"weeks":5}`)

	if len(payloads) != 1 {
		t.Fatalf("enqueued %d, want only the fifth recent week", len(payloads))
	}
	if !strings.HasSuffix(payloads[0].SourceURL, oldest) {
		t.Errorf("URL = %s, want %s", payloads[0].SourceURL, oldest)
	}
	if server.requested(tooOld) {
		t.Error("probed a week outside the bounded correction window")
	}
}

func TestDiscoverySkipsUnpublishedAndRetriesOtherErrors(t *testing.T) {
	t.Run("404 is not an error", func(t *testing.T) {
		_, srv := newDiscoveryServer(t, nil, nil)
		payloads, _ := runDiscovery(t, time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC), srv)
		if len(payloads) != 0 {
			t.Fatalf("enqueued %d unpublished files", len(payloads))
		}
	})

	t.Run("429 fails for retry", func(t *testing.T) {
		path := "/arquivos-lpc/2026/revendas_lpc_2026_10_18-2026_10_24.xlsx"
		_, srv := newDiscoveryServer(t, nil, map[string]int{path: http.StatusTooManyRequests})
		d := Discovery{
			Fetch:       discoveryFetcher(t, srv.URL),
			ListingBase: srv.URL + "/arquivos-lpc/",
			Enqueue: func(context.Context, ImportPayload, string) (bool, error) {
				t.Error("enqueued behind a rate limit")
				return false, nil
			},
			Now: func() time.Time { return time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC) },
		}
		err := d.Handle(context.Background(), jobs.Job{})
		if !errors.Is(err, source.ErrBadStatus) {
			t.Fatalf("error = %v, want retryable ErrBadStatus", err)
		}
	})
}

func TestDiscoveryClampsCorrectionWindow(t *testing.T) {
	tooOld := "/arquivos-lpc/2026/revendas_lpc_2026_09_13-2026_09_19.xlsx"
	server, srv := newDiscoveryServer(t, map[string]string{tooOld: "too-old"}, nil)
	payloads, _ := runDiscoveryPayload(t, time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC), srv, `{"weeks":99}`)
	if len(payloads) != 0 {
		t.Fatalf("enqueued %d outside the bounded window", len(payloads))
	}
	if server.requested(tooOld) {
		t.Error("requested a week beyond the five-week clamp")
	}
}

func TestDiscoveryRejectsBadPayload(t *testing.T) {
	_, srv := newDiscoveryServer(t, nil, nil)
	d := Discovery{
		Fetch:       discoveryFetcher(t, srv.URL),
		ListingBase: srv.URL + "/arquivos-lpc/",
		Enqueue:     func(context.Context, ImportPayload, string) (bool, error) { return false, nil },
	}
	if err := d.Handle(context.Background(), jobs.Job{Payload: []byte(`not-json`)}); err == nil {
		t.Fatal("bad payload accepted")
	}
}

func driftDiscovery(t *testing.T, srv *httptest.Server, now time.Time, enqueued *[]ImportPayload) Discovery {
	t.Helper()
	return Discovery{
		Fetch:       discoveryFetcher(t, srv.URL),
		ListingBase: srv.URL + "/arquivos-lpc/",
		Enqueue: func(_ context.Context, p ImportPayload, _ string) (bool, error) {
			*enqueued = append(*enqueued, p)
			return false, nil
		},
		Now:              func() time.Time { return now },
		MissingWeekGrace: 3 * 24 * time.Hour,
	}
}

// Wednesday 00:00 UTC after the week of 2026-11-29..12-05 closed: three days
// of grace have passed, so its station file must exist under a known name.
var driftNow = time.Date(2026, 12, 9, 0, 0, 20, 0, time.UTC)

func TestDiscoveryFailsWhenOverdueWeekIsMissingUnderEveryName(t *testing.T) {
	// ANP published the week, but under a root or name discovery does not
	// probe; a correction sweep reaches only an older week. That week still
	// enqueues and the job fails so the dead-job alert names the drift.
	previous := "/arquivos-lpc/2026/revendas_lpc_2026_11_22-2026_11_28.xlsx"
	_, srv := newDiscoveryServer(t, map[string]string{previous: "previous"}, nil)
	var enqueued []ImportPayload
	err := driftDiscovery(t, srv, driftNow, &enqueued).
		Handle(context.Background(), jobs.Job{Payload: []byte(`{"weeks":3}`)})

	if !errors.Is(err, ErrSourceDrift) {
		t.Fatalf("error = %v, want ErrSourceDrift", err)
	}
	if !strings.Contains(err.Error(), "2026-11-29..2026-12-05") ||
		!strings.Contains(err.Error(), "revendas_lpc_2026_11_29-2026_12_05.xlsx") {
		t.Errorf("error %q does not name the week and the probed names", err)
	}
	if len(enqueued) != 1 || !strings.HasSuffix(enqueued[0].SourceURL, previous) {
		t.Errorf("enqueued = %+v, want the reachable previous week", enqueued)
	}
}

func TestDiscoveryAcceptsOverdueWeekUnderAnyAdmittedName(t *testing.T) {
	for name, file := range map[string]string{
		"current": "revendas_lpc_2026_11_29-2026_12_05.xlsx",
		"legacy":  "revendas_lpc_2026-11-29_2026-12-05.xlsx",
	} {
		t.Run(name, func(t *testing.T) {
			_, srv := newDiscoveryServer(t, map[string]string{"/arquivos-lpc/2026/" + file: "detail"}, nil)
			var enqueued []ImportPayload
			if err := driftDiscovery(t, srv, driftNow, &enqueued).Handle(context.Background(), jobs.Job{}); err != nil {
				t.Fatalf("handle: %v", err)
			}
			if len(enqueued) != 1 {
				t.Fatalf("enqueued %d, want the overdue week", len(enqueued))
			}
		})
	}
}

func TestDiscoveryToleratesMissingWeekInsideGrace(t *testing.T) {
	// Tuesday noon: ANP has published as late as the Tuesday after a week.
	_, srv := newDiscoveryServer(t, nil, nil)
	var enqueued []ImportPayload
	err := driftDiscovery(t, srv, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), &enqueued).
		Handle(context.Background(), jobs.Job{})
	if err != nil {
		t.Fatalf("missing week inside grace failed the job: %v", err)
	}
}

// The week that crosses the year went into the folder of the new year in
// 2024/2025 and 2025/2026 and into the one of the old year in 2023/2024.
func TestDiscoveryFindsTheWeekThatCrossesTheYearInEitherFolder(t *testing.T) {
	for _, folder := range []string{"2026", "2027"} {
		for _, name := range []string{
			"revendas_lpc_2026_12_27-2027_01_02.xlsx",
			"revendas_lpc_2026-12-27_2027-01-02.xlsx",
		} {
			t.Run(folder+"/"+name, func(t *testing.T) {
				path := "/arquivos-lpc/" + folder + "/" + name
				_, srv := newDiscoveryServer(t, map[string]string{path: "detail"}, nil)
				var enqueued []ImportPayload
				now := time.Date(2027, 1, 6, 0, 0, 20, 0, time.UTC) // The grace has passed.
				if err := driftDiscovery(t, srv, now, &enqueued).Handle(context.Background(), jobs.Job{}); err != nil {
					t.Fatalf("handle: %v", err)
				}
				if len(enqueued) != 1 {
					t.Fatalf("enqueued %+v, want the week once", enqueued)
				}
				if p := enqueued[0]; p.SourceURL != srv.URL+path || p.SurveyStart != "2026-12-27" || p.SurveyEnd != "2027-01-02" {
					t.Errorf("payload = %+v", p)
				}
			})
		}
	}
}

// A file that ANP left in both folders is one week, not two.
func TestDiscoveryQueuesTheWeekThatCrossesTheYearOnce(t *testing.T) {
	name := "revendas_lpc_2026_12_27-2027_01_02.xlsx"
	_, srv := newDiscoveryServer(t, map[string]string{
		"/arquivos-lpc/2026/" + name: "detail", "/arquivos-lpc/2027/" + name: "detail",
	}, nil)
	payloads, _ := runDiscovery(t, time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC), srv)
	if len(payloads) != 1 {
		t.Fatalf("enqueued %+v, want the week once", payloads)
	}
}

func TestDiscoveryNamesBothFoldersWhenTheWeekThatCrossesTheYearIsMissing(t *testing.T) {
	server, srv := newDiscoveryServer(t, nil, nil)
	var enqueued []ImportPayload
	err := driftDiscovery(t, srv, time.Date(2027, 1, 6, 0, 0, 20, 0, time.UTC), &enqueued).Handle(context.Background(), jobs.Job{})
	if !errors.Is(err, ErrSourceDrift) || !strings.Contains(err.Error(), "/arquivos-lpc/2027/") || !strings.Contains(err.Error(), "/arquivos-lpc/2026/") {
		t.Fatalf("error = %v, want both folders", err)
	}
	if server.requested("/arquivos-lpc/2025/revendas_lpc_2026_12_27-2027_01_02.xlsx") {
		t.Error("probed a year that the week does not touch")
	}
}
