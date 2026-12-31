package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// TestCORS_CTB11 allows only the configured origin on the public route.
func TestCORS_CTB11(t *testing.T) {
	handler := PublicHandler{AllowedOrigins: []string{"https://landing.example"}}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, tc := range []struct {
		origin string
		allow  bool
	}{
		{"https://landing.example", true},
		{"https://evil.example", false},
		{"", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/contributors", nil)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.cors(next).ServeHTTP(w, req)
		got := w.Header().Get("Access-Control-Allow-Origin")
		if tc.allow && got != tc.origin {
			t.Fatalf("origin %q allow=%q", tc.origin, got)
		}
		if !tc.allow && got != "" {
			t.Fatalf("origin %q unexpectedly allowed", tc.origin)
		}
		if w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("credentials must stay disabled")
		}
	}
}

// Of every contributor route, only the two public reads answer a page of
// another origin, and only to GET.
func TestCORS_CTB11_OnlyTheTwoPublicReads(t *testing.T) {
	const origin = "https://landing.example"
	router := chi.NewRouter()
	PublicHandler{AllowedOrigins: []string{origin}}.RegisterRoutes(router)
	UserHandler{}.RegisterRoutes(router)
	AdminHandler{}.RegisterRoutes(router)
	open, total := []string{}, 0
	if err := chi.Walk(router, func(method, route string, _ http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		total++
		var handler http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
		for _, middleware := range slices.Backward(middlewares) {
			handler = middleware(handler)
		}
		request, answer := httptest.NewRequest(method, route, nil), httptest.NewRecorder()
		request.Header.Set("Origin", origin)
		handler.ServeHTTP(answer, request)
		if answer.Header().Get("Access-Control-Allow-Origin") != "" {
			open = append(open, method+" "+route)
			if allowed := answer.Header().Get("Access-Control-Allow-Methods"); allowed != "GET" {
				t.Errorf("%s allows %q", route, allowed)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(open)
	want := []string{"GET /v1/contributors", "GET /v1/contributors/stats", "OPTIONS /v1/contributors", "OPTIONS /v1/contributors/stats"}
	if !slices.Equal(open, want) || total != len(want)+13 {
		t.Fatalf("%d routes, open to other pages: %v", total, open)
	}
}

// TestAdminRoutes_CTB_RequireSession mounts contributor admin routes behind
// the shared admin session middleware.
func TestAdminRoutes_CTB_RequireSession(t *testing.T) {
	admin := &adminhttp.Handler{
		Service: &adminapp.Service{Keys: []admindomain.ConfiguredKey{{Hash: strings.Repeat("a", 64), Fingerprint: strings.Repeat("a", 12)}}},
		Origin:  "https://admin.example",
	}
	router := chi.NewRouter()
	router.Group(func(g chi.Router) {
		g.Use(admin.AdminMiddleware()...)
		g.Get("/v1/admin/github/contributors", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		g.Get("/v1/admin/contributor-claims", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	})
	for _, path := range []string{"/v1/admin/github/contributors", "/v1/admin/contributor-claims"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer account-access-token")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d", path, w.Code)
		}
	}
}

// TestUserRoutes_CTB_RequireSession refuses missing account proof.
func TestUserRoutes_CTB_RequireSession(t *testing.T) {
	router := chi.NewRouter()
	UserHandler{}.RegisterRoutes(router)
	req := httptest.NewRequest(http.MethodPost, "/v1/contributor/claims", strings.NewReader(`{"family_id":"11111111-1111-4111-8111-111111111111","access_token":"token","github_login":"octocat","operation_id":"22222222-2222-4222-8222-222222222222"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

type proofStore struct {
	application.Store
	claim domain.Claim
}

func (s proofStore) RunInTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	return fn(ctx, nil)
}

func (s proofStore) LockClaim(context.Context, pgx.Tx, string) (domain.Claim, error) {
	return s.claim, nil
}

func (s proofStore) SetClaimProof(_ context.Context, _ pgx.Tx, _, _, gistID string, status domain.ProofStatus, _ time.Time) (domain.Claim, error) {
	s.claim.GistID, s.claim.ProofStatus = gistID, status
	return s.claim, nil
}

type gistCounter struct {
	stubGitHubStats
	asked int
}

func (g *gistCounter) Gist(context.Context, string) (domain.Gist, error) {
	g.asked++
	return domain.Gist{}, domain.ErrNotFound
}

// TestClaimProof_CTB04_AttemptsPerAccount: each proof is one question to
// GitHub, so an account has five at once and regains one every ten minutes. A
// value that is no gist ID asks nothing and spends nothing.
func TestClaimProof_CTB04_AttemptsPerAccount(t *testing.T) {
	const first, second = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	now, gh := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), &gistCounter{}
	send := func(h http.Handler, account, gist string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/contributor/claims/33333333-3333-4333-8333-333333333333/proof",
			strings.NewReader(`{"family_id":"`+account+`","access_token":"token","gist_id":"`+gist+`"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	proofs := NewProofAllowance(func() time.Time { return now })
	routes := map[string]http.Handler{}
	for _, account := range []string{first, second} {
		router := chi.NewRouter()
		UserHandler{
			Service: &application.Service{Store: proofStore{claim: domain.Claim{AccountID: account, State: domain.ClaimPending, ExpiresAt: now.Add(time.Hour)}},
				GitHub: gh, Clock: func() time.Time { return now }, NewID: func() (string, error) { return first, nil }},
			Sessions: func(_ context.Context, family, _ string) (string, error) { return family, nil },
			Proofs:   proofs,
		}.RegisterRoutes(router)
		routes[account] = router
	}
	for range 10 {
		if w := send(routes[first], first, "public"); w.Code != http.StatusBadRequest {
			t.Fatalf("no gist ID: %d %s", w.Code, w.Body)
		}
	}
	for i := range 5 {
		if w := send(routes[first], first, "a1"); w.Code != http.StatusOK {
			t.Fatalf("proof %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	w := send(routes[first], first, "a1")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "contributor.quota") || w.Header().Get("Retry-After") != "601" || gh.asked != 5 {
		t.Fatalf("sixth proof: %d %s Retry-After=%q questions=%d", w.Code, w.Body, w.Header().Get("Retry-After"), gh.asked)
	}
	if w := send(routes[second], second, "a1"); w.Code != http.StatusOK {
		t.Fatalf("another account: %d %s", w.Code, w.Body)
	}
	now = now.Add(10 * time.Minute)
	if got := []int{send(routes[first], first, "a1").Code, send(routes[first], first, "a1").Code}; got[0] != http.StatusOK || got[1] != http.StatusTooManyRequests {
		t.Fatalf("ten minutes later: %v", got)
	}
}

// TestServiceError_CTB maps claim/profile failures to stable codes.
func TestServiceError_CTB(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		body string
	}{
		{domain.ErrInvalid, http.StatusBadRequest, "contributor.invalid"},
		{domain.ErrForbidden, http.StatusForbidden, "contributor.forbidden"},
		{domain.ErrNotFound, http.StatusNotFound, "contributor.not-found"},
		{domain.ErrConflict, http.StatusConflict, "contributor.conflict"},
		{domain.ErrQuota, http.StatusTooManyRequests, "contributor.quota"},
		{domain.ErrOverrideRequired, http.StatusConflict, "contributor.override-required"},
		{domain.ErrClaimState, http.StatusConflict, "contributor.claim-state"},
		{domain.ErrUnavailable, http.StatusServiceUnavailable, "contributor.unavailable"},
		// Admin mutation envelope errors keep the admin codes (ADM-12).
		{admindomain.ErrConflict, http.StatusConflict, "admin.conflict"},
		{admindomain.ErrInvalid, http.StatusBadRequest, "admin.invalid"},
		{admindomain.ErrUnauthorized, http.StatusUnauthorized, "admin.denied"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/contributor/claims", nil)
		writeServiceError(w, r, tc.err)
		if w.Code != tc.code {
			t.Fatalf("err=%v status=%d", tc.err, w.Code)
		}
		var payload struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.Error.Code != tc.body {
			t.Fatalf("err=%v body=%s", tc.err, w.Body.String())
		}
	}
}
