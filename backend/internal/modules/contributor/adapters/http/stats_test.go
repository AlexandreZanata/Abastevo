package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type stubStatsStore struct {
	application.Store
	snap   domain.Snapshot
	found  bool
	refuse error // what saving answers
}

func (s *stubStatsStore) GetSnapshot(context.Context, string) (domain.Snapshot, bool, error) {
	return s.snap, s.found, nil
}
func (s *stubStatsStore) SaveSnapshot(ctx context.Context, snap domain.Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.refuse != nil {
		return s.refuse
	}
	s.snap = snap
	s.found = true
	return nil
}
func (s *stubStatsStore) RunInTx(_ context.Context, fn func(context.Context, pgx.Tx) error) error {
	return fn(context.Background(), nil)
}

type stubGitHubStats struct {
	stats  []domain.GitHubContributorStat
	source string
	etag   string
	err    error
}

func (g stubGitHubStats) Contributors(context.Context) ([]string, string, error) {
	return nil, "", g.err
}
func (g stubGitHubStats) Gist(context.Context, string) (domain.Gist, error) {
	return domain.Gist{}, nil
}
func (g stubGitHubStats) ContributorStats(context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	return g.stats, g.source, g.etag, g.err
}

func TestPublicContributorsStats_HTTPAndFallback(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	store := &stubStatsStore{}
	gh := stubGitHubStats{
		source: domain.StatsSourceGitHubStats,
		etag:   `W/"etag1"`,
		stats: []domain.GitHubContributorStat{
			{Login: "AlexandreZanata", DisplayName: "AlexandreZanata", AvatarURL: "https://avatars.githubusercontent.com/u/163176324?v=4", Type: "User", Commits: 2501},
			{Login: "claude", DisplayName: "claude", Type: "User", Commits: 739},
			{Login: "codex", DisplayName: "codex", Type: "User", Commits: 37},
		},
	}
	svc := &application.Service{
		Store:  store,
		GitHub: gh,
		Repo:   "AlexandreZanata/Abastevo",
		Clock:  func() time.Time { return now },
	}
	router := chi.NewRouter()
	PublicHandler{Service: svc, AllowedOrigins: []string{"https://abastevo.com.br"}}.RegisterRoutes(router)

	req := httptest.NewRequest(http.MethodGet, "/v1/contributors/stats", nil)
	req.Header.Set("Origin", "https://abastevo.com.br")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "public, max-age=300" || w.Header().Get("Access-Control-Allow-Origin") != "https://abastevo.com.br" {
		t.Fatalf("headers=%v", w.Header())
	}
	var payload struct {
		Repo         string                         `json:"repo"`
		Stale        bool                           `json:"stale"`
		Source       string                         `json:"source"`
		TotalCommits int                            `json:"total_commits"`
		Contributors []domain.GitHubContributorStat `json:"contributors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Repo != "AlexandreZanata/Abastevo" || payload.Stale || payload.Source != "stats" || payload.TotalCommits != 3277 || len(payload.Contributors) != 3 {
		t.Fatalf("payload=%+v", payload)
	}
	if payload.Contributors[0].DisplayName != "AlexandreZanata" || payload.Contributors[0].Percentage != 76.3 {
		t.Fatalf("first=%+v", payload.Contributors[0])
	}

	// Expire snapshot and fail GitHub -> serves cached snapshot with stale=true
	svc.Clock = func() time.Time { return now.Add(2 * time.Hour) }
	svc.GitHub = stubGitHubStats{err: errors.New("down")}
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/v1/contributors/stats", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("stale status=%d body=%s", w2.Code, w2.Body.String())
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &payload); err != nil || !payload.Stale || payload.TotalCommits != 3277 {
		t.Fatalf("stale payload=%+v err=%v", payload, err)
	}

	// Unconfigured service returns 503 without inventing data
	w3 := httptest.NewRecorder()
	router2 := chi.NewRouter()
	PublicHandler{}.RegisterRoutes(router2)
	router2.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/v1/contributors/stats", nil))
	if w3.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured status=%d", w3.Code)
	}
}

// countingGitHub answers like the previous stub and counts the questions.
type countingGitHub struct {
	stubGitHubStats
	calls int
}

func (g *countingGitHub) ContributorStats(ctx context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	g.calls++
	return g.stubGitHubStats.ContributorStats(ctx)
}

// GitHub calculates its statistics again after every push. Until it finishes,
// it offers only the shorter list, which must not replace the full one (CTB-01).
func TestContributorStatsKeepTheFullListWhileGitHubCalculates(t *testing.T) {
	start := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	now := start
	full := stubGitHubStats{source: domain.StatsSourceGitHubStats, stats: []domain.GitHubContributorStat{
		{Login: "alexandrezanata", Commits: 3207}, {Login: "claude", Commits: 1368}, {Login: "codex", Commits: 37},
	}}
	short := stubGitHubStats{source: domain.StatsSourceGitHubContributors, stats: []domain.GitHubContributorStat{
		{Login: "alexandrezanata", Commits: 3797},
	}}
	store, gh := &stubStatsStore{}, &countingGitHub{stubGitHubStats: short}
	svc := &application.Service{Store: store, GitHub: gh, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }}
	read := func(when string, people, calls int, source string, stale bool) {
		t.Helper()
		before := gh.calls
		view, err := svc.PublicGitHubStats(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if len(view.Contributors) != people || view.Source != source || view.Stale != stale || gh.calls-before != calls {
			t.Fatalf("%s: %d people, source %q, stale %v, %d questions; want %d, %q, %v, %d",
				when, len(view.Contributors), view.Source, view.Stale, gh.calls-before, people, source, stale, calls)
		}
	}

	read("nothing stored: the short list is better than none", 1, 1, "contributors", false)
	now, gh.stubGitHubStats = now.Add(5*time.Minute), full
	read("GitHub finished", 3, 1, "stats", false)
	saved := now

	now, gh.stubGitHubStats = now.Add(time.Hour), short
	read("GitHub calculates again", 3, 1, "stats", true)
	if !store.snap.FetchedAt.Equal(saved) || len(store.snap.Stats) != 3 {
		t.Fatalf("the stored list changed: %+v", store.snap)
	}
	now = now.Add(time.Minute)
	read("a visit soon after does not ask again", 3, 0, "stats", true)
	now = now.Add(4 * time.Minute)
	read("five minutes later it asks again", 3, 1, "stats", true)

	now, gh.stubGitHubStats = now.Add(5*time.Minute), full
	read("GitHub finished again", 3, 1, "stats", false)
	if !store.snap.FetchedAt.Equal(now) {
		t.Fatalf("the new list was not stored: %v", store.snap.FetchedAt)
	}

	now, gh.stubGitHubStats = now.Add(24*time.Hour), short
	read("a full list of one day gives way to the short one", 1, 1, "contributors", false)
}

// A question that brought no new list counts for the rhythm of CTB-01: the
// reads that follow do not ask again before the pause ends.
func TestContributorStatsPauseAfterGitHubFails(t *testing.T) {
	start := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	full := stubGitHubStats{source: domain.StatsSourceGitHubStats, stats: []domain.GitHubContributorStat{
		{Login: "alexandrezanata", Commits: 3207}, {Login: "claude", Commits: 1368},
	}}
	old := domain.Snapshot{Repo: "AlexandreZanata/Abastevo", Logins: []string{"codex"}, StatsSource: domain.StatsSourceGitHubStats,
		FetchedAt: start.Add(-2 * time.Hour), Stats: []domain.GitHubContributorStat{{Login: "codex", Commits: 37}}}
	down := stubGitHubStats{err: errors.New("down")}
	for name, tc := range map[string]struct {
		store  *stubStatsStore
		gh     stubGitHubStats
		status int
		pause  time.Duration
	}{
		"nothing stored":            {&stubStatsStore{}, down, http.StatusServiceUnavailable, time.Minute},
		"an old list stored":        {&stubStatsStore{snap: old, found: true}, down, http.StatusOK, 5 * time.Minute},
		"a list that is not stored": {&stubStatsStore{refuse: domain.ErrUnavailable}, full, http.StatusServiceUnavailable, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			now, gh := start, &countingGitHub{stubGitHubStats: tc.gh}
			svc := &application.Service{Store: tc.store, GitHub: gh, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }}
			router := chi.NewRouter()
			PublicHandler{Service: svc}.RegisterRoutes(router)
			read := func(times, status, calls int, stale bool) {
				t.Helper()
				before := gh.calls
				for range times {
					w := httptest.NewRecorder()
					router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/contributors/stats", nil))
					if w.Code != status || (status == http.StatusOK && strings.Contains(w.Body.String(), `"stale":true`) != stale) {
						t.Fatalf("status=%d body=%s, want %d with stale %v", w.Code, w.Body, status, stale)
					}
				}
				if got := gh.calls - before; got != calls {
					t.Fatalf("%d reads asked GitHub %d times, want %d", times, got, calls)
				}
			}
			read(10, tc.status, 1, true)
			now = now.Add(tc.pause - time.Second)
			read(10, tc.status, 0, true)
			now = now.Add(time.Second)
			read(10, tc.status, 1, true)
			now, gh.stubGitHubStats, tc.store.refuse = now.Add(tc.pause), full, nil
			read(10, http.StatusOK, 1, false)
			if len(tc.store.snap.Stats) != 2 {
				t.Fatalf("the new list was not stored: %+v", tc.store.snap)
			}
		})
	}
}

// A list without anybody is an answer too: it is shown, and the next question
// waits for the pause of one minute (CTB-01).
func TestContributorStatsPauseAfterAnEmptyList(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	gh := &countingGitHub{stubGitHubStats: stubGitHubStats{source: domain.StatsSourceGitHubContributors}}
	svc := &application.Service{Store: &stubStatsStore{}, GitHub: gh, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }}
	read := func(people, questions int) {
		t.Helper()
		for range 10 {
			if view, err := svc.PublicGitHubStats(context.Background()); err != nil || len(view.Contributors) != people {
				t.Fatalf("view=%+v err=%v, want %d people", view, err, people)
			}
		}
		if gh.calls != questions {
			t.Fatalf("%d questions so far, want %d", gh.calls, questions)
		}
	}
	read(0, 1)
	now = now.Add(59 * time.Second)
	read(0, 1)
	now, gh.stats = now.Add(time.Second), []domain.GitHubContributorStat{{Login: "alexandrezanata", Commits: 3797}}
	read(1, 2)
}

// waitingGitHub holds its first question until the test lets it go.
type waitingGitHub struct {
	stubGitHubStats
	calls            atomic.Int32
	entered, release chan struct{}
}

func (g *waitingGitHub) ContributorStats(ctx context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	if g.calls.Add(1) == 1 {
		close(g.entered)
		<-g.release
	}
	return g.stubGitHubStats.ContributorStats(ctx)
}

// One question runs at a time: the others get what is stored without waiting.
func TestContributorStatsAskGitHubOnceAtATime(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	gh := &waitingGitHub{entered: make(chan struct{}), release: make(chan struct{}), stubGitHubStats: stubGitHubStats{
		source: domain.StatsSourceGitHubStats, stats: []domain.GitHubContributorStat{{Login: "alexandrezanata", Commits: 3207}, {Login: "claude", Commits: 1368}},
	}}
	store := &stubStatsStore{found: true, snap: domain.Snapshot{Repo: "AlexandreZanata/Abastevo", StatsSource: domain.StatsSourceGitHubStats,
		FetchedAt: now.Add(-2 * time.Hour), Stats: []domain.GitHubContributorStat{{Login: "codex", Commits: 37}}}}
	svc := &application.Service{Store: store, GitHub: gh, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }}
	first := make(chan error, 1)
	go func() {
		view, err := svc.PublicGitHubStats(context.Background())
		if err == nil && (view.Stale || len(view.Contributors) != 2) {
			err = fmt.Errorf("first read: %+v", view)
		}
		first <- err
	}()
	<-gh.entered
	view, err := svc.PublicGitHubStats(context.Background())
	if err != nil || !view.Stale || len(view.Contributors) != 1 || gh.calls.Load() != 1 {
		t.Errorf("read during the question: view=%+v err=%v questions=%d", view, err, gh.calls.Load())
	}
	close(gh.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

// leavingGitHub sees the reader leave while GitHub answers.
type leavingGitHub struct {
	stubGitHubStats
	leave context.CancelFunc
}

func (g leavingGitHub) ContributorStats(ctx context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	g.leave()
	if err := ctx.Err(); err != nil {
		return nil, "", "", err
	}
	return g.stubGitHubStats.ContributorStats(ctx)
}

// The list serves every reader, so the question does not end with the one who
// started it, and a reader who leaves does not count as a failure of GitHub.
func TestContributorStatsQuestionOutlivesItsReader(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	ctx, leave := context.WithCancel(context.Background())
	store := &stubStatsStore{}
	svc := &application.Service{Store: store, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }, GitHub: leavingGitHub{leave: leave, stubGitHubStats: stubGitHubStats{
		source: domain.StatsSourceGitHubStats, stats: []domain.GitHubContributorStat{{Login: "alexandrezanata", Commits: 3207}},
	}}}
	_, _ = svc.PublicGitHubStats(ctx)
	if view, err := svc.PublicGitHubStats(context.Background()); err != nil || view.Stale || !store.found {
		t.Fatalf("the next reader got view=%+v err=%v stored=%v", view, err, store.found)
	}
}

// The administrator's refresh follows the same rule, once per minute.
func TestContributorRefreshKeepsTheFullList(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	store := &stubStatsStore{found: true, snap: domain.Snapshot{
		Repo: "AlexandreZanata/Abastevo", Logins: []string{"alexandrezanata", "claude"}, StatsSource: domain.StatsSourceGitHubStats, FetchedAt: now.Add(-10 * time.Minute),
		Stats: []domain.GitHubContributorStat{{Login: "alexandrezanata", Commits: 3207}, {Login: "claude", Commits: 1368}},
	}}
	gh := &countingGitHub{stubGitHubStats: stubGitHubStats{source: domain.StatsSourceGitHubContributors, stats: []domain.GitHubContributorStat{{Login: "alexandrezanata", Commits: 3797}}}}
	svc := &application.Service{Store: &adminStatsStore{store}, GitHub: gh, Repo: "AlexandreZanata/Abastevo", Clock: func() time.Time { return now }}
	for i, step := range []struct {
		after time.Duration
		calls int
	}{{0, 1}, {30 * time.Second, 1}, {30 * time.Second, 2}} {
		now = now.Add(step.after)
		view, err := svc.AdminGitHubContributors(context.Background(), true)
		if err != nil || len(view.Logins) != 2 || !view.Stale || gh.calls != step.calls {
			t.Fatalf("refresh %d: err=%v logins=%d stale=%v questions=%d, want 2, true, %d", i, err, len(view.Logins), view.Stale, gh.calls, step.calls)
		}
	}
}

type adminStatsStore struct{ *stubStatsStore }

func (adminStatsStore) ListActiveGitHubLinks(context.Context, pgx.Tx) ([]domain.GitHubLink, error) {
	return nil, nil
}
func (adminStatsStore) ListOpenClaims(context.Context, pgx.Tx, time.Time) ([]domain.Claim, error) {
	return nil, nil
}
