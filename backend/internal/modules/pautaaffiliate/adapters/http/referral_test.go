package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	"github.com/go-chi/chi/v5"
)

func TestConsentOnlySameOriginWithoutAutomaticEnrollment(t *testing.T) {
	const origin = "https://example.test"
	const accept = `{"code":"TEST-7","consent":true}`
	for _, tc := range []struct {
		name, body, origin string
		enabled            bool
		keySize, want      int
	}{
		{"disabled", accept, origin, false, 32, 404},
		{"missing key", accept, origin, true, 0, 503},
		{"cross-origin", accept, "https://outside.test", true, 32, 403},
		{"no origin", accept, "", true, 32, 403},
		{"no consent", `{"code":"TEST-7"}`, origin, true, 32, 400},
		{"ambiguous", `{"consent":false,"Consent":true,"code":"TEST-7"}`, origin, true, 32, 400},
		{"other field", `{"consent":true,"code":"TEST-7","bps":1}`, origin, true, 32, 400},
		{"invalid code", `{"consent":true,"code":"!"}`, origin, true, 32, 400},
		{"oversized", strings.Repeat("x", 1025), origin, true, 32, 413},
		{"yes", accept, origin, true, 32, 204},
		{"withdraw", `{"consent":false}`, origin, true, 0, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := chi.NewRouter()
			Referral{Store: adapters.Store{Enabled: tc.enabled, CookieKey: []byte(strings.Repeat("x", tc.keySize))}, Origin: origin}.RegisterRoutes(r)
			req := httptest.NewRequest("POST", "/v1/pauta/referral", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d", w.Code)
			}
			cookies := w.Result().Cookies()
			if tc.want != 204 {
				if len(cookies) != 0 {
					t.Fatal("refused request set cookie")
				}
				return
			}
			if len(cookies) != 1 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cookie response")
			}
			c := cookies[0]
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Domain != "" || c.Path != "/" || c.Name != CookieName {
				t.Error("unsafe cookie")
			}
			if tc.name == "yes" {
				if c.MaxAge != 2592000 || c.Value == "" {
					t.Error("lifetime or value")
				}
			} else if c.MaxAge != -1 || c.Value != "" {
				t.Error("withdrawal")
			}
		})
	}
}
