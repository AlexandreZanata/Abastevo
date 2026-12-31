package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestSupportRefusalNamesALostPermission(t *testing.T) {
	for code, want := range map[string]struct {
		err    error
		status int
	}{
		"admin.forbidden": {auth.ErrForbidden, http.StatusForbidden},
		"admin.denied":    {auth.ErrUnauthorized, http.StatusUnauthorized},
		// Signing in again is for the person to choose: the text would be lost.
		"admin.sign-in-required": {auth.ErrSignInAge, http.StatusForbidden},
		"support.conflict":       {auth.ErrConflict, http.StatusConflict},
		"support.unavailable":    {auth.ErrUnavailable, http.StatusServiceUnavailable},
	} {
		w := httptest.NewRecorder()
		refused(w, httptest.NewRequest(http.MethodPost, "/", nil), want.err)
		if w.Code != want.status || !strings.Contains(w.Body.String(), code) {
			t.Errorf("%v: %d %s", want.err, w.Code, w.Body)
		}
	}
}

// The log names why a support request could not be answered, and nothing for a
// refusal.
func TestSupportFailureLeavesItsCause(t *testing.T) {
	cause := &pgconn.PgError{Code: "40P01", Message: "private company"}
	for want, err := range map[string]error{"40P01": fmt.Errorf("%w: %w", auth.ErrUnavailable, cause), "": fmt.Errorf("%w: %w", auth.ErrConflict, cause)} {
		w, r := httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(httpapi.WithFailureNote(r.Context()))
		refused(w, r, err)
		if got := httpapi.NotedFailure(r.Context()); got != want || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%v: noted %q, want %q; %s", err, got, want, w.Body)
		}
	}
}
