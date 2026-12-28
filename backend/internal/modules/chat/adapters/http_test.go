package adapters

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUnconfiguredServersNeverExposeALoginOrToken(t *testing.T) {
	for _, p := range []string{"/", "/authorize", "/mcp", "/token", "/manage", "/challenge"} {
		w := httptest.NewRecorder()
		New(Config{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != 503 {
			t.Fatal(p)
		}
	}
}
