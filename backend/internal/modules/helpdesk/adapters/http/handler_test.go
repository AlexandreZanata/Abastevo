package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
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

// The support routes over a store and a storage that fail.
type failingSupport struct {
	SupportStore
	err error
}

func (s failingSupport) Queue(context.Context, domain.Status, *application.Position, int) ([]application.Report, error) {
	return nil, s.err
}

func (s failingSupport) SupportReport(context.Context, string) (application.Report, error) {
	return application.Report{}, s.err
}

type readyFile struct{ application.Store }

func (readyFile) FileByID(_ context.Context, id string) (application.StoredFile, error) {
	return application.StoredFile{File: application.File{ID: id, Kind: domain.Picture, State: domain.Ready, Bytes: 4}, FinalKey: "private/key"}, nil
}

type failingObjects struct {
	application.Objects
	err error
}

func (o failingObjects) Open(context.Context, string, int64, int64, int64) (io.ReadCloser, error) {
	return nil, o.err
}

func (o failingObjects) PutPart(context.Context, string, int, []byte) error { return o.err }

// An outage leaves its class for the log and nothing else. A refusal, a
// helpdesk that is switched off and a full download place leave none.
func TestSupportOutageLeavesItsCause(t *testing.T) {
	const id = "5c000000-0000-4000-8000-000000000001"
	const private = "private subject of the account"
	outage := fmt.Errorf("%w: %w", application.ErrUnavailable, &pgconn.PgError{Code: "42501", Message: private})
	broken := failingObjects{err: errors.New("https://storage.invalid/" + private)}
	service := func(objects application.Objects) *application.Service {
		return &application.Service{Store: readyFile{}, Objects: objects, Secret: []byte(strings.Repeat("synthetic", 4)),
			NewID: func() (string, error) { return id, nil }}
	}
	on := service(broken)
	file := on.AdminLink(id, "").URL
	for name, tc := range map[string]struct {
		service     *application.Service
		err         error
		path, class string
		status      int
		full        bool
	}{
		"queue":          {on, outage, "/v1/admin/helpdesk/reports", "42501", 503, false},
		"report":         {on, outage, "/v1/admin/helpdesk/reports/" + id, "42501", 503, false},
		"storage":        {on, nil, file, "unknown", 503, false},
		"not found":      {on, application.ErrNotFound, "/v1/admin/helpdesk/reports/" + id, "", 404, false},
		"switched off":   {service(nil), outage, "/v1/admin/helpdesk/reports", "", 503, false},
		"no place free":  {on, nil, file, "", 503, true},
		"a bad position": {on, outage, "/v1/admin/helpdesk/reports?cursor=x", "", 400, false},
	} {
		t.Run(name, func(t *testing.T) {
			admin, router := NewAdmin(nil, failingSupport{err: tc.err}, tc.service, nil, on.Secret), chi.NewRouter()
			admin.RegisterRoutes(router)
			ctx := httpapi.WithFailureNote(t.Context())
			if tc.full {
				for range cap(admin.downloads) {
					admin.downloads <- struct{}{}
				}
				var leave context.CancelFunc
				ctx, leave = context.WithCancel(ctx)
				leave()
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, tc.path, nil))
			if w.Code != tc.status || httpapi.NotedFailure(ctx) != tc.class {
				t.Errorf("%d with cause %q, want %d %q", w.Code, httpapi.NotedFailure(ctx), tc.status, tc.class)
			}
			if tc.status == 503 && !strings.Contains(w.Body.String(), `"helpdesk.unavailable"`) || strings.Contains(w.Body.String(), "private") {
				t.Errorf("answer %s", w.Body)
			}
		})
	}
}

// The owner's routes and the support routes map an error in the same way.
func TestARefusalLeavesNoCause(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request, error){"support": refuse, "owner": fail} {
		for _, tc := range []struct {
			err    error
			class  string
			status int
		}{
			{application.ErrConflict, "", 409},
			{application.Wait{Err: application.ErrRateLimited}, "", 429},
			{fmt.Errorf("%w: %w", application.ErrUnavailable, &pgconn.PgError{Code: "53300"}), "53300", 503},
		} {
			ctx, w := httpapi.WithFailureNote(t.Context()), httptest.NewRecorder()
			answer(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil), tc.err)
			if w.Code != tc.status || httpapi.NotedFailure(ctx) != tc.class {
				t.Errorf("%s: %v gives %d with cause %q", name, tc.err, w.Code, httpapi.NotedFailure(ctx))
			}
		}
	}
	ctx, w := httpapi.WithFailureNote(t.Context()), httptest.NewRecorder()
	busy(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || httpapi.NotedFailure(ctx) != "" {
		t.Errorf("busy: %d with cause %q", w.Code, httpapi.NotedFailure(ctx))
	}
}

// The storage error stays behind the refusal of the service.
func TestStorageErrorsKeepTheirCause(t *testing.T) {
	cause := errors.New("synthetic outage")
	service := &application.Service{Objects: failingObjects{err: cause}}
	_, opened := service.Open(t.Context(), application.Content{}, 0, 1)
	stored := service.StorePart(t.Context(), application.PartTarget{Length: 1}, []byte("x"))
	for _, err := range []error{opened, stored} {
		if !errors.Is(err, application.ErrUnavailable) || !errors.Is(err, cause) {
			t.Errorf("%v", err)
		}
	}
}
