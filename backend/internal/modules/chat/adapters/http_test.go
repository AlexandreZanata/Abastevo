package adapters

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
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

func TestPortalAliasAndMissingProbeFailClosed(t *testing.T) {
	const origin = "https://chat.example.invalid"
	index := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("portal")}}
	s := &server{Config: Config{Origin: origin, Portal: index}}
	for path, status := range map[string]int{"/": 200, "/conectar/": 200, "/authorize": 400, "/readyz": 503} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, origin+path, nil))
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || status == 200 && w.Body.String() != "portal" {
			t.Errorf("%s status %d, want %d", path, w.Code, status)
		}
	}
}

func TestReadinessIsBoundToOriginAndHidesDependencyErrors(t *testing.T) {
	const origin = "https://chat.example.invalid"
	fail := false
	count := 0
	s := &server{Config: Config{Origin: origin, Ready: func(ctx context.Context) error {
		count++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded probe")
		}
		if fail {
			return errors.New("synthetic private details")
		}
		return nil
	}}}
	for _, tc := range []struct {
		host, path, header string
		broken             bool
		status             int
	}{
		{"other.invalid", "/readyz", "", false, 400},
		{"chat.example.invalid", "/readyz?private=1", "", false, 400},
		{"chat.example.invalid", "/readyz", "https://other.invalid", false, 403},
		{"chat.example.invalid", "/readyz", "", true, 503},
		{"chat.example.invalid", "/readyz", "", false, 204},
	} {
		fail = tc.broken
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "https://"+tc.host+tc.path, nil)
		if tc.header != "" {
			r.Header.Set("Origin", tc.header)
		}
		s.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() > 0 {
			t.Errorf("unexpected readiness response for %s (%d)", tc.path, w.Code)
		}
	}
	if count != 2 {
		t.Fatal("invalid requests reached probe")
	}
}
