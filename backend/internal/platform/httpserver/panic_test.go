package httpserver

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func panicRouter(logs *bytes.Buffer) Router {
	router := NewRouter(testOptions(logs).Logger)
	crash := func(cause any) http.HandlerFunc {
		return func(http.ResponseWriter, *http.Request) { panic(cause) }
	}
	router.Get("/v1/things/{id}", crash("synthetic person data"))
	router.Get("/v1/orgs/{org_id}/things", crash(errors.New("synthetic person data")))
	router.Get("/v1/bug", func(w http.ResponseWriter, r *http.Request) {
		var missing []int
		_, _ = io.WriteString(w, string(rune(missing[len(r.URL.Path)])))
	})
	router.Get("/v1/late", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first half")
		panic("late")
	})
	router.Get("/v1/aborted", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first half")
		panic(http.ErrAbortHandler)
	})
	return router
}

func TestAPanicNamesItsPlaceAndNeverItsValue(t *testing.T) {
	for _, tc := range []struct{ path, route, kind string }{
		{"/v1/things/secret-id", "/v1/things/{id}", "string"},
		{"/v1/orgs/secret-id/things", "/v1/orgs/{org_id}/things", "*errors.errorString"},
		{"/v1/bug?secret-id", "/v1/bug", "runtime.boundsError"},
	} {
		var logs bytes.Buffer
		w := httptest.NewRecorder()
		panicRouter(&logs).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code < 500 {
			t.Fatalf("%s answered %d", tc.path, w.Code)
		}
		line := ""
		for _, record := range strings.Split(logs.String(), "\n") {
			if strings.Contains(record, "http.panic") {
				line = record
			}
		}
		for _, want := range []string{tc.route, tc.kind, "httpserver.panicRouter", "panic_test.go:"} {
			if !strings.Contains(line, want) {
				t.Errorf("%s: the record lacks %q: %s", tc.path, want, line)
			}
		}
		for _, private := range []string{"synthetic person data", "secret-id"} {
			if strings.Contains(logs.String()+w.Body.String(), private) {
				t.Errorf("%s leaked %q: %s", tc.path, private, logs.String())
			}
		}
	}
}

func TestAHalfSentAnswerIsCutInsteadOfCompleted(t *testing.T) {
	var logs bytes.Buffer
	server := httptest.NewServer(panicRouter(&logs))
	for _, path := range []string{"/v1/late", "/v1/aborted"} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			continue // cut before the first byte left
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err == nil || strings.Contains(string(body), "Internal Server Error") {
			t.Errorf("%s: a broken answer looks complete: %q %v", path, body, err)
		}
	}
	server.Close()
	if n := strings.Count(logs.String(), "http.panic"); n != 1 {
		t.Errorf("%d panics recorded, want only the real one: %s", n, logs.String())
	}
	if n := strings.Count(logs.String(), "http.request"); n != 2 {
		t.Errorf("%d requests recorded, want both", n)
	}
}
