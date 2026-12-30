package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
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
