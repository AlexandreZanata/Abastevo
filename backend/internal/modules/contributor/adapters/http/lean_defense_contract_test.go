package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// B-BR-CTB-10: a page holds 1 to 50 contributors. A page inside the limits gets as far as the service, which is absent
// here, and another one is refused before it.
func TestDefensePublicContributorsPageLimit(t *testing.T) {
	router := chi.NewRouter()
	PublicHandler{}.RegisterRoutes(router)
	for query, want := range map[string]int{
		"": http.StatusServiceUnavailable, "?limit=1": http.StatusServiceUnavailable, "?limit=50": http.StatusServiceUnavailable,
		"?limit=51": http.StatusBadRequest, "?limit=0": http.StatusBadRequest, "?limit=-1": http.StatusBadRequest, "?limit=ten": http.StatusBadRequest,
	} {
		answer := httptest.NewRecorder()
		router.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/v1/contributors"+query, nil))
		if answer.Code != want {
			t.Errorf("%q: status %d, want %d", query, answer.Code, want)
		}
	}
}
