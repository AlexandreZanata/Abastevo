package httpserver

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOnlyUnexpectedlySlowRequestsWarn(t *testing.T) {
	var logs bytes.Buffer
	logger := testOptions(&logs).Logger
	router := NewRouter(logger)
	router.Use(WarnSlow(logger, 20*time.Millisecond, func(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/stream") }))
	slow := func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(30 * time.Millisecond)
		w.WriteHeader(http.StatusTeapot)
	}
	router.Get("/v1/stations/{station_id}", slow)
	router.Get("/v1/orgs/{org_id}/things", slow)
	router.Get("/v1/posts/{id}/stream", slow)
	router.Get("/v1/quick", func(http.ResponseWriter, *http.Request) {})
	warned := func(target string) string {
		logs.Reset()
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
		found := ""
		for line := range strings.Lines(logs.String()) {
			if strings.Contains(line, `"http.slow"`) {
				found += line
			}
		}
		return found
	}
	for target, template := range map[string]string{
		"/v1/stations/secret-id?lat=-23.551234&lon=-46.6": "/v1/stations/{station_id}",
		"/v1/orgs/secret-id/things?q=private":             "/v1/orgs/{org_id}/things",
	} {
		line := warned(target)
		for _, want := range []string{`"level":"WARN"`, `"route":"` + template + `"`, `"status":418`, `"duration_ms":`, `"method":"GET"`} {
			if strings.Count(line, "\n") != 1 || !strings.Contains(line, want) {
				t.Errorf("%s: want one warning with %s: %q", target, want, line)
			}
		}
		for _, private := range []string{"secret-id", "-23.55", "private\""} {
			if strings.Contains(line, private) {
				t.Errorf("the warning holds %q: %s", private, line)
			}
		}
	}
	for _, target := range []string{"/v1/quick", "/v1/posts/x/stream"} {
		if line := warned(target); line != "" {
			t.Errorf("%s warned: %s", target, line)
		}
	}
}
