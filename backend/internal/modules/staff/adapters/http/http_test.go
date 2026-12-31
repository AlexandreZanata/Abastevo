package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TestCatalog_STF01_NoMutationRoutes proves no endpoint can modify the role
// catalog; only GET /v1/admin/roles exists.
func TestCatalog_STF01_NoMutationRoutes(t *testing.T) {
	router := chi.NewRouter()
	AdminHandler{Service: &application.Service{}}.RegisterRoutes(router)
	methods := map[string][]string{}
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		methods[route] = append(methods[route], method)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := methods["/v1/admin/roles"]
	if len(got) != 1 || got[0] != http.MethodGet {
		t.Fatalf("catalog methods=%v", got)
	}
	for route, values := range methods {
		if strings.HasPrefix(route, "/v1/admin/roles") && route != "/v1/admin/roles" {
			t.Fatalf("unexpected catalog route %s %v", route, values)
		}
	}
}

// TestCatalog_STF01_Response returns the code-frozen catalog.
func TestCatalog_STF01_Response(t *testing.T) {
	router := chi.NewRouter()
	AdminHandler{Service: &application.Service{}}.RegisterRoutes(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/roles", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	var payload struct {
		Version string            `json:"catalog_version"`
		Roles   []domain.RoleInfo `json:"roles"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.Version != domain.CatalogVersion || len(payload.Roles) != len(domain.Catalog()) {
		t.Fatalf("payload=%s err=%v", w.Body.String(), err)
	}
}

// TestRoles_STF04_DoNotAuthorizeAdmin keeps every role outside the admin auth
// path.
func TestRoles_STF04_DoNotAuthorizeAdmin(t *testing.T) {
	admin := &adminhttp.Handler{
		Service: &adminapp.Service{Keys: []admindomain.ConfiguredKey{{Hash: strings.Repeat("a", 64), Fingerprint: strings.Repeat("a", 12)}}},
		Origin:  "https://admin.example",
	}
	router := chi.NewRouter()
	router.Group(func(g chi.Router) {
		g.Use(admin.AdminMiddleware()...)
		g.Get("/v1/admin/roles", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	})
	for _, role := range domain.Catalog() {
		req := httptest.NewRequest(http.MethodGet, "/v1/admin/roles", nil)
		req.Header.Set("X-Staff-Role", role.Code)
		req.Header.Set("Authorization", "Bearer account-access-token")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("role %s authorized admin: %d", role.Code, w.Code)
		}
	}
}

// TestServiceError_STF maps assignment failures to stable codes.
func TestServiceError_STF(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		body string
	}{
		{domain.ErrInvalid, http.StatusBadRequest, "staff.invalid"},
		{domain.ErrIneligible, http.StatusConflict, "staff.account-ineligible"},
		{domain.ErrConflict, http.StatusConflict, "staff.exists"},
		{domain.ErrAlreadyRevoked, http.StatusConflict, "staff.already-revoked"},
		{domain.ErrNotFound, http.StatusNotFound, "staff.not-found"},
		{domain.ErrUnavailable, http.StatusServiceUnavailable, "staff.unavailable"},
		// Admin mutation envelope errors keep the admin codes (ADM-12).
		{admindomain.ErrConflict, http.StatusConflict, "admin.conflict"},
		{admindomain.ErrInvalid, http.StatusBadRequest, "admin.invalid"},
		{admindomain.ErrUnauthorized, http.StatusUnauthorized, "admin.denied"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/admin/accounts/x/roles", nil)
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

// failingStore stands for a database that cannot answer.
type failingStore struct {
	application.Store
	err error
}

func (s failingStore) ListByAccount(context.Context, string) ([]domain.Assignment, error) {
	return nil, s.err
}

// TestAccountRoles_STF07_FailureLeavesItsCause keeps the answer of an outage and
// leaves the class of its cause for the log, never a text.
func TestAccountRoles_STF07_FailureLeavesItsCause(t *testing.T) {
	const path = "/v1/admin/accounts/5b000000-0000-4000-8000-000000000001/roles"
	for _, tc := range []struct {
		path, class string
		status      int
	}{
		{path, "42501", http.StatusServiceUnavailable},
		{"/v1/admin/accounts/other/roles", "", http.StatusBadRequest},
	} {
		router := chi.NewRouter()
		cause := fmt.Errorf("%w: %w", domain.ErrUnavailable, &pgconn.PgError{Code: "42501", Message: "private text"})
		AdminHandler{Service: &application.Service{Store: failingStore{err: cause}}}.RegisterRoutes(router)
		ctx, w := httpapi.WithFailureNote(t.Context()), httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, tc.path, nil))
		if w.Code != tc.status || httpapi.NotedFailure(ctx) != tc.class || strings.Contains(w.Body.String(), "private text") {
			t.Errorf("%s: %d with cause %q: %s", tc.path, w.Code, httpapi.NotedFailure(ctx), w.Body)
		}
	}
}
