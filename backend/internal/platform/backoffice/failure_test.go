package backoffice

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	evidencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
)

// A person who closed the page is not a failure; a request that ran out of time
// is one.
func TestNoteLeavesOutARequestThatWasCancelled(t *testing.T) {
	noted, real := 0, noteFailure
	noteFailure = func(context.Context, error) { noted++ }
	t.Cleanup(func() { noteFailure = real })
	left, leave := context.WithCancel(t.Context())
	leave()
	late, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	for name, tc := range map[string]struct {
		ctx  context.Context
		want int
	}{"cancelled": {left, 0}, "late": {late, 1}, "running": {t.Context(), 1}} {
		noted = 0
		w := httptest.NewRecorder()
		failed(w, httptest.NewRequestWithContext(tc.ctx, http.MethodGet, "/", nil), causeStorage)
		if noted != tc.want || w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d causes, answer %d", name, noted, w.Code)
		}
	}
}

func TestPhotoCause(t *testing.T) {
	refused := fmt.Errorf("read: %w", &pgconn.PgError{Code: "42501"})
	for name, tc := range map[string]struct{ err, want error }{
		"changed bytes":           {fmt.Errorf("photo: %w", evidencepg.ErrPhotoUnverified), causeMismatch},
		"no answer of the object": {errors.New("GET f/photo-1: 500"), causeStorage},
		"refused by the database": {refused, refused},
	} {
		if got := photoCause(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
