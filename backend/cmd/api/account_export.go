package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/http"
	privacyjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/jobs"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// registerAccountExport mounts the account data export (B-BR-EXP-01…11).
// Off by default: the routes then do not exist.
func registerAccountExport(r chi.Router, cfg config.Config, pool *pgxpool.Pool, accounts *account.Service) {
	if !cfg.AccountExportEnabled {
		return
	}
	privacyhttp.AccountExportHandler{
		Ports: privacyapp.AccountExportPorts{
			NewID:  jobs.NewUUIDv4,
			Store:  privacyadapters.AccountExportStore{Pool: pool},
			Source: privacyadapters.AccountSource{Pool: pool},
			Enqueue: func(ctx context.Context, tx pgx.Tx, id string) error {
				_, err := jobs.Enqueue(ctx, tx, privacyjobs.AccountExportKind, privacyjobs.AccountExportPayload(id), "account-export:"+id, 5, time.Time{})
				return err
			},
		},
		Authenticate: func(w http.ResponseWriter, r *http.Request, family, access string) (string, bool) {
			owner, err := sessionOwner(accounts.ValidateAccess)(r.Context(), family, access)
			if err == nil {
				return owner, true
			}
			if errors.Is(err, httpapi.ErrProofUnavailable) {
				w.Header().Set("Retry-After", "5")
				httpapi.WriteError(w, r, http.StatusServiceUnavailable, "account.unavailable", "account service unavailable", nil)
				return "", false
			}
			code := "account.session-invalid"
			if verdict := accountdomain.VerdictCode(err); verdict == "session-expired" || verdict == "session-revoked" {
				code = "account." + verdict
			}
			httpapi.WriteError(w, r, http.StatusUnauthorized, code, "valid account proof required", nil)
			return "", false
		},
		// Five downloads at once, then one a minute per account.
		Downloads: readlimit.NewAllowance[string](5, time.Minute, nil),
	}.RegisterRoutes(r)
}
