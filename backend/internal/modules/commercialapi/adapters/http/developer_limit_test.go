package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
)

func TestDeveloperPortalIsBoundedPerAccount(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	account := "a"
	r := chi.NewRouter()
	DeveloperHandler{
		PortalOrigin: "https://portal.example.invalid",
		Validate:     func(context.Context, string, string) (string, error) { return account, nil },
		Logout:       func(context.Context, string) error { return nil },
		Limiter:      adapters.NewTokenBucket(8, func() time.Time { return now }),
	}.RegisterRoutes(r)
	call := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/developer/logout", strings.NewReader(`{"family_id":"f","access_token":"t"}`))
		req.Header.Set("Origin", "https://portal.example.invalid")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	for i := range developerBurst {
		if w := call(); w.Code != http.StatusNoContent {
			t.Fatalf("call %d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := call(); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("flood: %d %v", w.Code, w.Header())
	}
	account = "b"
	if w := call(); w.Code != http.StatusNoContent {
		t.Fatalf("another account: %d", w.Code)
	}
}
