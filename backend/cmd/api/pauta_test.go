package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// Without the abastevo-pauta secret the server starts, the payment webhook is
// closed, no referral cookie exists and a purchase needs an account first.
func TestPautaIsClosedWithoutItsSecret(t *testing.T) {
	setInventoryEnvironment(t)
	for _, name := range []string{"MODE", "PRICE_ID", "LINK_ID", "LINK_URL", "PORTAL_URL", "WEBHOOK_SECRET", "SALES", "AFFILIATES", "COOKIE_KEY"} {
		t.Setenv("ANPFUEL_PAUTA_"+name, "")
	}
	stopped := errors.New("checked")
	err := runWithRouterCheck(func(router chi.Router) error {
		for path, want := range map[string]int{
			"/v1/pauta/webhook":  http.StatusServiceUnavailable,
			"/v1/pauta/referral": http.StatusNotFound,
			"/v1/pauta/checkout": http.StatusBadRequest,
		} {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "https://abastevo.com.br")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != want {
				t.Errorf("POST %s = %d, want %d: %s", path, w.Code, want, w.Body)
			}
			if w.Header().Get("Set-Cookie") != "" {
				t.Errorf("POST %s sets a cookie", path)
			}
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatal("the API did not start:", err)
	}
}
