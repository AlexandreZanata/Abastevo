package adapters

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestMonthlyAndGuardianRefuseBadRequests_COIN23_COIN24(t *testing.T) {
	r := chi.NewRouter()
	Handler{}.RegisterRoutes(r) // the literal path wins over {public_alias}
	MonthlyHandler{Now: func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
		ShowsGuardian: func(context.Context, string) (bool, error) { t.Fatal("asked about a guardian"); return false, nil }}.RegisterRoutes(r)
	for _, v := range []string{"month=", "month=2027-01", "month=2025-12", "month=2026-13", "month=2026-12-01", "month=2026-12&month=2026-11",
		"state=mt", "state=SP&municipality_code=5103403", "municipality_code=5103403", "limit=51", "account_id=x", "month=%ZZ"} {
		request(t, r, "GET", "/monthly?"+v, "", 400)
	}
	for _, path := range []string{"/v1/stations/x/guardian", "/v1/stations/11111111-0000-4000-8000-000000000001/guardian?account_id=x"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 400 {
			t.Errorf("%s answered %d", path, w.Code)
		}
	}
}
