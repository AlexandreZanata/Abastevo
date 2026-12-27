package http

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestOfflineFeedbackFailsClosedByDefault(t *testing.T) {
	service := newTestService()
	h := Handler{Service: service, Sessions: service.sessioned}
	r := chi.NewRouter()
	h.RegisterRoutes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/v1/feedback/capabilities", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"idempotent_writes":false`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("unexpected offline capability status %d", w.Code)
	}
	const id = "3ec596c9-819a-47aa-ac43-366c09dcced1"
	const original = `{"family_id":"fam-1","access_token":"tok-1","station_id":"s","product":"GASOLINE_ADDITIVED","text":"ok"`
	for _, tc := range []struct {
		extra  string
		keys   []string
		status int
	}{
		{"", []string{id}, 400}, {`,"offline":true`, nil, 400}, {`,"offline":true`, []string{"bad"}, 400},
		{`,"offline":true`, []string{id, id}, 400}, {`,"offline":true`, []string{id}, 503},
	} {
		req := httptest.NewRequest("POST", "/v1/feedback/comments", strings.NewReader(original+tc.extra+"}"))
		req.Header.Set("Content-Type", "application/json")
		for _, key := range tc.keys {
			req.Header.Add("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("offline status %d want %d", w.Code, tc.status)
		}
	}
	if len(service.comments) != 0 {
		t.Fatal("offline request silently fell back to a legacy write")
	}
}

func TestOfflineFeedbackRevisionCannotFallBackToAnOnlineWrite(t *testing.T) {
	service := newTestService()
	r := chi.NewRouter()
	Handler{Service: service, Sessions: service.sessioned}.RegisterRoutes(r)
	const id = "3ec596c9-819a-47aa-ac43-366c09dcced1"
	for path, field := range map[string]string{"/votes": `,"choice":"VALID"`, "/report": `,"reason":"synthetic"`} {
		for _, invalid := range []string{`,"offline":true`, `,"expected_revision":1`, `,"offline":false,"expected_revision":1`, `,"offline":true,"expected_revision":null`, `,"offline":true,"expected_revision":0`, `,"offline":true,"expected_revision":1.1`, `,"offline":true,"expected_revision":2147483648`} {
			req := httptest.NewRequest("POST", "/v1/feedback/comments/"+id+path, strings.NewReader(authed+field+invalid+"}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", id)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != 400 {
				t.Fatal("invalid offline revision accepted", path, w.Code)
			}
		}
	}
}
