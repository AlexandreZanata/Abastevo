package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5/pgconn"
)

// An old sign-in is not a lost session: the panel ends the page on a 401.
func TestLifecycleRefusalNamesAnOldSignIn(t *testing.T) {
	for code, want := range map[string]struct {
		err    error
		status int
	}{
		"admin.sign-in-required": {admin.ErrSignInAge, http.StatusForbidden},
		"admin.denied":           {admin.ErrUnauthorized, http.StatusUnauthorized},
		"admin.forbidden":        {admin.ErrForbidden, http.StatusForbidden},
	} {
		w := httptest.NewRecorder()
		suspensionAdminError(w, httptest.NewRequest(http.MethodPost, "/", nil), want.err)
		if w.Code != want.status || !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
			t.Errorf("%v: %d %s", want.err, w.Code, w.Body)
		}
	}
}

// The log names why a company command could not be answered; a refusal is no
// failure, and the answer never carries the text of the database.
func TestLifecycleFailureLeavesItsCause(t *testing.T) {
	cause := &pgconn.PgError{Code: "40P01", Message: "private company"}
	for want, err := range map[string]error{"40P01": fmt.Errorf("%w: %w", admin.ErrUnavailable, cause), "": fmt.Errorf("%w: %w", admin.ErrConflict, cause)} {
		w, r := httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(httpapi.WithFailureNote(r.Context()))
		suspensionAdminError(w, r, err)
		if got := httpapi.NotedFailure(r.Context()); got != want || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%v: noted %q, want %q; %s", err, got, want, w.Body)
		}
	}
}
