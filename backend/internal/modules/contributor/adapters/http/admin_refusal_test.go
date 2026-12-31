package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// A person who loses the permission, the session or the replay while the
// request runs is told so; only a real failure answers 503 and leaves its cause
// for the log.
func TestAdminRefusalInsideTheMutationIsNotAnOutage(t *testing.T) {
	var noted []error
	real := noteFailure
	noteFailure = func(_ context.Context, err error) { noted = append(noted, err) }
	t.Cleanup(func() { noteFailure = real })
	for code, want := range map[string]struct {
		err    error
		status int
	}{
		"admin.forbidden":         {admindomain.ErrForbidden, http.StatusForbidden},
		"admin.denied":            {admindomain.ErrUnauthorized, http.StatusUnauthorized},
		"admin.conflict":          {admindomain.ErrConflict, http.StatusConflict},
		"admin.invalid":           {admindomain.ErrInvalid, http.StatusBadRequest},
		"contributor.unavailable": {admindomain.ErrUnavailable, http.StatusServiceUnavailable},
	} {
		noted = nil
		w := httptest.NewRecorder()
		writeServiceError(w, httptest.NewRequest(http.MethodPost, "/", nil), want.err)
		if w.Code != want.status || !strings.Contains(w.Body.String(), code) {
			t.Errorf("%v: %d %s", want.err, w.Code, w.Body)
		}
		if outage := want.status == http.StatusServiceUnavailable; outage != (len(noted) == 1 && noted[0] == want.err) || !outage && noted != nil {
			t.Errorf("%v left %v for the log", want.err, noted)
		}
	}
}
