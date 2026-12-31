package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	privacydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// failingExports answers every read and request with one error, when it has one.
type failingExports struct {
	*downloadStore
	err error
}

func (s failingExports) Find(ctx context.Context, account, id string) (privacydomain.AccountExport, error) {
	if s.err != nil {
		return privacydomain.AccountExport{}, s.err
	}
	return s.downloadStore.Find(ctx, account, id)
}

func (s failingExports) Create(_ context.Context, r privacydomain.AccountExport, _ time.Time, _ func(context.Context, pgx.Tx) error) (privacydomain.AccountExport, bool, error) {
	return r, false, s.err
}

// B-BR-EXP-07: no answer of the export may be stored on its way, neither the document nor a refusal. The refusal of the
// session is written by the account module, here without a header of its own.
func TestDefenseExportAnswersAreNeverStored(t *testing.T) {
	requested := readyExport(1)
	requested.export.Status, requested.export.RequestedAt = privacydomain.StatusRequested, time.Now()
	expired := readyExport(1)
	expired.export.ExpiresAt = time.Now().Add(-time.Hour)
	const session = `{"family_id":"f","access_token":"a"}`
	for name, c := range map[string]struct {
		path, body string
		store      failingExports
		denied     bool
		used       bool // the downloads of the account are spent
		want       int
	}{
		"request":           {"/v1/accounts/exports", session, failingExports{downloadStore: readyExport(1)}, false, false, http.StatusAccepted},
		"request too soon":  {"/v1/accounts/exports", session, failingExports{err: privacydomain.ExportLimitError{RetryAfter: time.Hour}}, false, false, http.StatusTooManyRequests},
		"request with id":   {"/v1/accounts/exports", downloadBody, failingExports{}, false, false, http.StatusBadRequest},
		"no body":           {"/v1/accounts/exports", "", failingExports{}, false, false, http.StatusBadRequest},
		"no session":        {"/v1/accounts/exports", session, failingExports{}, true, false, http.StatusUnauthorized},
		"deleted account":   {"/v1/accounts/exports", session, failingExports{err: privacydomain.ErrExportGone}, false, false, http.StatusUnauthorized},
		"no database":       {"/v1/accounts/exports", session, failingExports{err: errors.New("down")}, false, false, http.StatusServiceUnavailable},
		"status":            {AccountExportStatusPath, session, failingExports{downloadStore: requested}, false, false, http.StatusOK},
		"status of another": {AccountExportStatusPath, downloadBody, failingExports{err: privacydomain.ErrNotFound}, false, false, http.StatusNotFound},
		"download":          {AccountExportDownloadPath, downloadBody, failingExports{downloadStore: readyExport(2)}, false, false, http.StatusOK},
		"too many":          {AccountExportDownloadPath, downloadBody, failingExports{downloadStore: readyExport(2)}, false, true, http.StatusTooManyRequests},
		"not ready":         {AccountExportDownloadPath, downloadBody, failingExports{downloadStore: requested}, false, false, http.StatusConflict},
		"expired":           {AccountExportDownloadPath, downloadBody, failingExports{downloadStore: expired}, false, false, http.StatusGone},
	} {
		t.Run(name, func(t *testing.T) {
			downloads := readlimit.NewAllowance[string](1, time.Hour, nil)
			if c.used {
				downloads.Spend("owner")
			}
			router := chi.NewRouter()
			AccountExportHandler{
				Ports: privacyapp.AccountExportPorts{Store: c.store, NewID: func() (string, error) { return "export", nil }},
				Authenticate: func(w http.ResponseWriter, _ *http.Request, _, _ string) (string, bool) {
					if c.denied {
						w.WriteHeader(http.StatusUnauthorized)
					}
					return "owner", !c.denied
				},
				Downloads: downloads,
			}.RegisterRoutes(router)
			request := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.body))
			request.Header.Set("Content-Type", "application/json")
			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, request)
			result := answer.Result()
			if _, err := io.Copy(io.Discard, result.Body); err != nil {
				t.Fatal(err)
			}
			if result.StatusCode != c.want || result.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d, cache %q", result.StatusCode, result.Header.Get("Cache-Control"))
			}
		})
	}
}
