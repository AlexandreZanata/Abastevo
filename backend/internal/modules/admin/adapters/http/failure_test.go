package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5/pgconn"
)

// watched gives a handler that records what Failed learns.
func watched(store *fakeStore) (Handler, *[]Failure) {
	var failures []Failure
	return testHandler(store, func(h *Handler) {
		h.Failed = func(_ context.Context, f Failure) { failures = append(failures, f) }
	}), &failures
}

func refusal(kind error, code string) error {
	return fmt.Errorf("%w: %w", kind, &pgconn.PgError{Code: code, Message: "private person"})
}

// TestFailure_NamesTheCauseOnce: the answer of a 503 stays as it was, and the
// hook learns the route and the SQLSTATE, never the text of the database.
func TestFailure_NamesTheCauseOnce(t *testing.T) {
	const body = `{"reason":"synthetic logout reason"}`
	for name, tc := range map[string]struct {
		prepare func(*fakeStore)
		request *http.Request
		code    string
		want    Failure
	}{
		"session check": {func(s *fakeStore) { s.authErr = refusal(domain.ErrUnavailable, "42501") },
			sessionRequest(http.MethodGet, "/v1/admin/session", ""), "admin.unavailable", Failure{"GET", "/v1/admin/session", "42501"}},
		"command": {func(s *fakeStore) { s.mutationErr = refusal(domain.ErrUnavailable, "40P01") },
			sessionRequest(http.MethodDelete, "/v1/admin/session", body), "admin.unavailable", Failure{"DELETE", "/v1/admin/session", "40P01"}},
		"grants": {func(s *fakeStore) { s.mutationErr = refusal(entdomain.ErrUnavailable, "53300") },
			sessionRequest(http.MethodPost, "/v1/admin/sessions/revoke-all", body), "entitlement.unavailable", Failure{"POST", "/v1/admin/sessions/revoke-all", "53300"}},
		"out of time": {func(s *fakeStore) {
			s.mutationErr = fmt.Errorf("%w: %w", domain.ErrUnavailable, context.DeadlineExceeded)
		},
			sessionRequest(http.MethodDelete, "/v1/admin/session", body), "admin.unavailable", Failure{"DELETE", "/v1/admin/session", "timeout"}},
		"no cause": {func(s *fakeStore) { s.mutationErr = domain.ErrUnavailable },
			sessionRequest(http.MethodDelete, "/v1/admin/session", body), "admin.unavailable", Failure{"DELETE", "/v1/admin/session", "unknown"}},
		"template and not the address": {func(*fakeStore) {},
			sessionRequest(http.MethodGet, "/v1/admin/accounts/"+testMutation, ""), "admin.unavailable", Failure{"GET", "/v1/admin/accounts/{id}", "unknown"}},
	} {
		t.Run(name, func(t *testing.T) {
			store := successStore()
			tc.prepare(store)
			handler, failures := watched(store)
			w := serve(t, handler, tc.request)
			want := `{"error":{"code":"` + tc.code + `","details":[],"message":"admin request refused","trace_id":""}}`
			if w.Code != http.StatusServiceUnavailable || strings.TrimSpace(w.Body.String()) != want {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if len(*failures) != 1 || (*failures)[0] != tc.want {
				t.Fatalf("failures=%+v, want %+v", *failures, tc.want)
			}
		})
	}
}

func TestFailure_SaysNothingWithoutOne(t *testing.T) {
	ok := sessionRequest(http.MethodGet, "/v1/admin/session", "")
	forbidden := sessionRequest(http.MethodDelete, "/v1/admin/session", `{"reason":"synthetic logout reason"}`)
	forbidden.Header.Del(csrfHeader)
	handler, failures := watched(successStore())
	for want, req := range map[int]*http.Request{http.StatusOK: ok, http.StatusForbidden: forbidden} {
		if w := serve(t, handler, req); w.Code != want {
			t.Fatalf("status=%d want=%d", w.Code, want)
		}
	}
	// The person closed the page: the store fails, and nobody waits.
	left, cancel := context.WithCancel(t.Context())
	cancel()
	store := successStore()
	store.authErr = fmt.Errorf("%w: %w", domain.ErrUnavailable, context.Canceled)
	gone, goneFailures := watched(store)
	serve(t, gone, sessionRequest(http.MethodGet, "/v1/admin/session", "").WithContext(left))
	if len(*failures)+len(*goneFailures) != 0 {
		t.Fatalf("failures=%+v %+v", *failures, *goneFailures)
	}
}

// A refusal of the person is not a failure of the server, whatever it wraps.
func TestFailure_KeepsTheOtherAnswers(t *testing.T) {
	store := successStore()
	store.mutationErr = fmt.Errorf("%w: %w", domain.ErrConflict, errors.New("private person"))
	handler, failures := watched(store)
	w := serve(t, handler, sessionRequest(http.MethodDelete, "/v1/admin/session", `{"reason":"synthetic logout reason"}`))
	if w.Code != http.StatusConflict || len(*failures) != 0 {
		t.Fatalf("status=%d failures=%+v", w.Code, *failures)
	}
}

// A page that is switched off answers 503 on purpose. Only an answer that said
// so stays silent: a cause that was noted is still told.
func TestFailure_StaysSilentForAnExpectedRefusal(t *testing.T) {
	handler, failures := watched(successStore())
	answer := func(note error) {
		h := handler.reportFailure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpapi.NoteExpected(r.Context())
			httpapi.NoteFailure(r.Context(), note)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		h.ServeHTTP(httptest.NewRecorder(), sessionRequest(http.MethodGet, "/v1/admin/helpdesk/reports", ""))
	}
	answer(nil)
	if len(*failures) != 0 {
		t.Fatalf("a switched-off page is no failure: %+v", *failures)
	}
	answer(&pgconn.PgError{Code: "42501"})
	if len(*failures) != 1 || (*failures)[0].Cause != "42501" {
		t.Fatalf("a noted cause is told: %+v", *failures)
	}
}
