package http

import (
	"context"
	"errors"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessBoundary(t *testing.T) {
	h := Handler{
		Validate: func(_ context.Context, family, token string) (string, error) {
			if family == "session" && token == "valid" {
				return "account", nil
			}
			if token == "outage" {
				return "", httpapi.ErrProofUnavailable
			}
			return "", errors.New("expired")
		},
		Logout: func(_ context.Context, family string) error {
			if family != "session" {
				t.Fatal("wrong family")
			}
			return nil
		},
	}
	m := chi.NewRouter()
	h.RegisterRoutes(m)
	const proof = `{"family_id":"session","access_token":"valid"}`
	const origin = "https://abastevo.com.br"
	for _, test := range []struct {
		path, body, origin string
		want               int
	}{
		{"checkout", proof, origin, 503}, {"portal", proof, origin, 503}, {"status", proof, "", 403}, {"status", proof, "https://example.invalid", 403},
		{"status", `{"family_id":"session","access_token":"bad"}`, origin, 401},
		{"status", `{"family_id":"session","access_token":"outage"}`, origin, 503},
		{"status", `{"family_id":"session","access_token":"bad","access_token":"valid"}`, origin, 400},
		{"checkout", `{"family_id":"session","access_token":"valid","price":1}`, origin, 400},
		{"proposals", proof, origin, 400}, {"logout", proof, origin, 204}, {"logout?sid=1", proof, origin, 400}, {"revoke", strings.Repeat("x", 4100), origin, 413},
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/revendas/"+test.path, strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", test.origin)
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, req)
		if rec.Code != test.want || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || strings.Contains(rec.Body.String(), "session") {
			t.Errorf("%s = %d, want %d", test.path, rec.Code, test.want)
		}
	}
	for path, code := range map[string]int{"catalog": 200, "proposals/invalid": 404} {
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/revendas/"+path, nil))
		if rec.Code != code || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(path, rec.Code)
		}
		if path == "catalog" && rec.Body.String() != `{"amount_centavos":7990,"sales":false}` {
			t.Fatal("unsafe catalog")
		}
	}
}
