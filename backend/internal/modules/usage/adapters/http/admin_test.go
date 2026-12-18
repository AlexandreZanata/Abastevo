package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/go-chi/chi/v5"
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
