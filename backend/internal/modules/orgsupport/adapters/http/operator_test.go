package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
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
