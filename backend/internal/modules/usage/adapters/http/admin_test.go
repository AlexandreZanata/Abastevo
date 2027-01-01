package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type store struct {
	fail error
}

func (s store) Add(context.Context, map[application.Key]int64, string) error { return nil }
func (s store) StepCounts(context.Context, string, string) (map[application.Key]int64, error) {
	return map[application.Key]int64{
		{Day: "2026-12-18", Step: domain.PriceReads}:          12,
		{Day: "2026-12-17", Step: domain.PremiumCatalogReads}: 2,
	}, s.fail
}
func (s store) AccountsCreated(context.Context, string, string) (map[string]int64, error) {
	return map[string]int64{"2026-12-17": 1}, s.fail
}
func (s store) ActivePaidAccounts(context.Context, time.Time) (int64, error) { return 4, s.fail }

func serve(t *testing.T, s store, target string) *httptest.ResponseRecorder {
	t.Helper()
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	r := chi.NewRouter()
	AdminHandler{Service: &application.Service{Store: s, Now: func() time.Time { return now }}}.RegisterRoutes(r)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestUsageReportListsEveryDayWithTheFourSteps(t *testing.T) {
	rec := serve(t, store{}, "/v1/admin/usage?days=2")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	want := `{"time_zone":"America/Sao_Paulo","active_paid_accounts":4,"days":[` +
		`{"day":"2026-12-18","price_reads":12,"premium_status_checks":0,"premium_catalog_reads":0,"purchase_verifications":0,"accounts_created":0},` +
		`{"day":"2026-12-17","price_reads":0,"premium_status_checks":0,"premium_catalog_reads":2,"purchase_verifications":0,"accounts_created":1}]}`
	if got := rec.Body.String(); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

func TestUsageReportDefaultsTo30DaysAndRejectsBadWindows(t *testing.T) {
	rec := serve(t, store{}, "/v1/admin/usage")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if n := len(decodeDays(t, rec)); n != domain.DefaultReportDays {
		t.Errorf("default days = %d", n)
	}
	for _, query := range []string{"days=0", "days=401", "days=x", "days=1&days=2", "days=", "days=3.5"} {
		if rec := serve(t, store{}, "/v1/admin/usage?"+query); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d", query, rec.Code)
		}
	}
	if rec := serve(t, store{fail: errors.New("db down")}, "/v1/admin/usage?days=2"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("store failure: status = %d", rec.Code)
	}
}

// The 503 of an administrative read says nothing, and the log record of the
// request gets one class: never the text of the error.
func TestAFailedReadLeavesItsCauseForTheLog(t *testing.T) {
	denied := &pgconn.PgError{Code: "42501", Message: "permission denied for synthetic_private_table"}
	report := func(s store) http.Handler {
		r := chi.NewRouter()
		AdminHandler{Service: &application.Service{Store: s, Now: time.Now}}.RegisterRoutes(r)
		return r
	}
	owner := func(s overviewSource) http.Handler {
		return Overview(application.Dashboard{Store: s, Now: time.Now})
	}
	groups := func(err error) http.Handler {
		return http.HandlerFunc(CrashHandler{Enabled: true, Store: &fakeCrashes{err: err}}.Groups)
	}
	for _, tt := range []struct {
		name, target string
		handler      http.Handler
		status       int
		class        string
	}{
		{"usage", "/v1/admin/usage", report(store{fail: denied}), 503, "42501"},
		{"owner numbers", OwnerOverviewPath, owner(overviewSource{summaryError: denied}), 503, "42501"},
		{"owner counts", OwnerOverviewPath, owner(overviewSource{store: store{fail: denied}}), 503, "42501"},
		{"crashes", "/v1/admin/crashes", groups(denied), 503, "42501"},
		{"a good read", OwnerOverviewPath, owner(overviewSource{}), 200, ""},
		{"a bad question", "/v1/admin/usage?days=0", report(store{fail: denied}), 400, ""},
	} {
		ctx := httpapi.WithFailureNote(t.Context())
		w := httptest.NewRecorder()
		tt.handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, tt.target, nil))
		if got := httpapi.NotedFailure(ctx); w.Code != tt.status || got != tt.class {
			t.Errorf("%s: %d with the cause %q, want %d and %q", tt.name, w.Code, got, tt.status, tt.class)
		}
		if strings.Contains(w.Body.String(), "42501") || strings.Contains(w.Body.String(), "synthetic") {
			t.Errorf("%s: the answer tells the cause: %s", tt.name, w.Body)
		}
	}
}
