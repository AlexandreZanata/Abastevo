package http

import (
	"context"
	"errors"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivateOperationsTakeOwnerOnlyFromLiveProof(t *testing.T) {
	const origin = "https://abastevo.com.br"
	const proof = `{"family_id":"one","access_token":"synthetic"}`
	revoked := ""
	h := Handler{Service: &app.Service{}, Origin: origin,
		Validate: func(_ context.Context, f, k string) (string, error) {
			if f == "outage" {
				return "", httpapi.ErrProofUnavailable
			}
			if f != "one" || k != "synthetic" {
				return "", errors.New("raw credentials never shown")
			}
			return "owner", nil
		},
		Logout: func(_ context.Context, f string) error { revoked = f; return nil },
	}
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	assert := func(path, body, from string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/pauta/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", from)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "synthetic") {
			t.Errorf("%s %d want %d (%s)", path, w.Code, status, w.Body.String())
		}
		return w
	}
	for _, route := range []string{"logout", "status", "checkout", "edition", "portal"} {
		assert(route, proof, "https://external.example", 403)
		assert(route, strings.Replace(proof, "one", "other", 1), origin, 401)
		assert(route, strings.Replace(proof, "one", "outage", 1), origin, 503)
		assert(route, strings.Replace(proof, "}", `,"account_id":"other"}`, 1), origin, 400)
		assert(route, proof+strings.Repeat(" ", 4096), origin, 413)
		assert(route+"?debug=1", proof, origin, 400)
	}
	assert("checkout", strings.Replace(proof, "}", `,"code":"OTHER"}`, 1), origin, 400)
	assert("checkout", proof, origin, 503)
	assert("portal", proof, origin, 503)
	assert("edition", strings.Replace(proof, "}", `,"city":"5103403","liters":50,"brand":"Uma marca","revision":"123"}`, 1), origin, 403)
	st := assert("status", proof, origin, 200)
	if !strings.Contains(st.Body.String(), `"active":false`) || !strings.Contains(st.Body.String(), `"cities":[]`) {
		t.Fatal(st.Body.String())
	}
	if revoked != "" {
		t.Fatal("unverified revocation")
	}
	assert("logout", proof, origin, 204)
	if revoked != "one" {
		t.Fatal("wrong session")
	}
}
