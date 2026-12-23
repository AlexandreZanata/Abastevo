package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// The console signs the person out on 401, so an outage must not answer it.
func TestDeveloperPortalKeepsTheSessionDuringAnOutage(t *testing.T) {
	var proof error
	r := chi.NewRouter()
	DeveloperHandler{
		PortalOrigin: "https://portal.example.invalid",
		Validate:     func(context.Context, string, string) (string, error) { return "", proof },
		Logout:       func(context.Context, string) error { return nil },
	}.RegisterRoutes(r)
	for want, err := range map[int]error{
		http.StatusServiceUnavailable: httpapi.ErrProofUnavailable,
		http.StatusUnauthorized:       errors.New("expired"),
	} {
		proof = err
		req := httptest.NewRequest(http.MethodPost, "/v1/developer/logout", strings.NewReader(`{"family_id":"f","access_token":"t"}`))
		req.Header.Set("Origin", "https://portal.example.invalid")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%v = %d %s, want %d", err, w.Code, w.Body, want)
		}
	}
}
