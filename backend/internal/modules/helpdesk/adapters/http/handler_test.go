package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// The requests below are refused before the store or the storage is reached,
// so neither has anything behind it.
type noStore struct{ application.Store }

type noObjects struct{ application.Objects }

func mounted(objects application.Objects, sessions func(context.Context, string, string) (string, error)) http.Handler {
	service := &application.Service{Store: noStore{}, Objects: objects, Secret: []byte(strings.Repeat("synthetic", 4)),
		NewID: func() (string, error) { return "", errors.New("unused") }}
	router := chi.NewRouter()
	NewHandler(service, sessions, service.Secret, "https://test.invalid", nil).RegisterRoutes(router)
	return router
}

type unread struct{ t *testing.T }

func (u unread) Read([]byte) (int, error) {
	u.t.Error("the body of a refused request was read")
	return 0, errors.New("unused")
}

func expect(t *testing.T, router http.Handler, req *http.Request, status int, code string) {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != status || out.Error.Code != code || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%s %s: %d %q %q, want %d %q", req.Method, req.URL.Path, w.Code, out.Error.Code, w.Header().Get("Cache-Control"), status, code)
	}
}

func jsonRequest(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestEveryRouteIsUnavailableWithoutStorage(t *testing.T) {
	router := mounted(nil, nil)
	for _, route := range []struct{ method, path string }{
		{"POST", "/v1/helpdesk/reports/list"}, {"POST", "/v1/helpdesk/reports"}, {"POST", "/v1/helpdesk/reports/x/read"},
		{"POST", "/v1/helpdesk/reports/x/messages"}, {"POST", "/v1/helpdesk/reports/x/close"}, {"POST", "/v1/helpdesk/files"},
		{"POST", "/v1/helpdesk/files/x/complete"}, {"POST", "/v1/helpdesk/files/x/status"}, {"POST", "/v1/helpdesk/files/x/link"},
		{"PUT", "/v1/helpdesk/files/x/parts/0"}, {"GET", "/v1/helpdesk/content/x"}, {"POST", "/v1/helpdesk/web-codes"},
		{"POST", "/v1/helpdesk/web-sessions"}, {"POST", "/v1/helpdesk/web-sessions/end"},
	} {
		expect(t, router, httptest.NewRequest(route.method, route.path, unread{t}), 503, "helpdesk.unavailable")
	}
}

func TestTheProofNamesExactlyOneCredential(t *testing.T) {
	router := mounted(noObjects{}, func(_ context.Context, family, _ string) (string, error) {
		if family == "outage" {
			return "", httpapi.ErrProofUnavailable
		}
		return "", errors.New("no such session")
	})
	const list = "/v1/helpdesk/reports/list"
	for body, want := range map[string]struct {
		status int
		code   string
	}{
		`{}`:                    {400, "helpdesk.invalid"},
		`{"family_id":"a"}`:     {400, "helpdesk.invalid"},
		`{"helpdesk_token":""}`: {400, "helpdesk.invalid"},
		`{"family_id":"a","access_token":"b","helpdesk_token":"c"}`: {400, "helpdesk.invalid"},
		`{"family_id":"a","access_token":"b","account_id":"c"}`:     {400, "helpdesk.invalid"},
		`{"family_id":"a","access_token":"b"}`:                      {401, "helpdesk.auth-required"},
		`{"family_id":"outage","access_token":"b"}`:                 {503, "helpdesk.unavailable"},
		`{"family_id":"` + strings.Repeat("a", maxBody) + `"}`:      {413, "helpdesk.too-large"},
	} {
		expect(t, router, jsonRequest(list, body), want.status, want.code)
	}
	form := jsonRequest(list, `{"family_id":"a","access_token":"b"}`)
	form.Header.Set("Content-Type", "text/plain")
	expect(t, router, form, 400, "helpdesk.invalid")
}

func TestAForgedAddressIsRefusedBeforeAnyByte(t *testing.T) {
	router := mounted(noObjects{}, nil)
	for _, req := range []*http.Request{
		httptest.NewRequest("PUT", "/v1/helpdesk/files/x/parts/0?expires=99999999999&token="+strings.Repeat("0", 64), unread{t}),
		httptest.NewRequest("PUT", "/v1/helpdesk/files/x/parts/0", unread{t}),
		httptest.NewRequest("GET", "/v1/helpdesk/content/x?expires=99999999999&token="+strings.Repeat("0", 64), nil),
		httptest.NewRequest("GET", "/v1/helpdesk/content/x", nil),
	} {
		expect(t, router, req, 403, "helpdesk.auth-required")
	}
}
