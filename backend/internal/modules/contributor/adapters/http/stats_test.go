package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type stubStatsStore struct {
	application.Store
	snap  domain.Snapshot
	found bool
}

func (s *stubStatsStore) GetSnapshot(context.Context, string) (domain.Snapshot, bool, error) {
	return s.snap, s.found, nil
}
func (s *stubStatsStore) SaveSnapshot(_ context.Context, snap domain.Snapshot) error {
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
