package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/driverphotos"
	drivers "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	safetyhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/safety/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// newMonthlyVisits is the one count of a month that the ranking and the own place
// share in this process (B-BR-COIN-23, -25).
func newMonthlyVisits(pool *pgxpool.Pool) *drivers.Tally {
	return drivers.NewTally(drivers.CountMonth(pool), time.Now)
}

func registerDriverProfiles(r chi.Router, d safetyDeps, cfg config.Config, visits *drivers.Tally) {
	open := moderationCaseOpener(d.Moderation)
	drivers.Handler{
		// Six photos at once, then one every five minutes per account.
		Uploads: readlimit.NewAllowance[string](6, 5*time.Minute, nil),
		Store: drivers.Store{
			Pool: d.Pool, Photos: driverphotos.Storage{Config: cfg.R2}, StrongCompression: cfg.PhotoStrongCompression,
			OpenCase: func(ctx context.Context, tx pgx.Tx, photo, reason string) (string, error) {
				id, _, err := open(ctx, tx, moderationdomain.TargetDriverPhoto, photo, reason, "public driver photo report")
				return id, err
			},
		},
		Authenticate: func(r *http.Request, family, access string) (drivers.Owner, error) {
			owner, err := d.Accounts.ValidateAccess(r.Context(), family, access)
			if err != nil {
				return drivers.Owner{}, driverAuthError(err)
			}
			contributor, key, err := d.SignedOwner(r, owner)
			if err != nil {
				return drivers.Owner{}, driverAuthError(err)
			}
			return drivers.Owner{ID: owner, Guard: func(ctx context.Context, tx pgx.Tx) error {
				if err := d.AccountRows.RequireQualitySessionTx(ctx, tx, owner, family, access, contributor, d.Accounts.Hasher, time.Now().Unix()); err != nil {
					return driverAuthError(err)
				}
				return driverAuthError(identityadapters.RequireQualitySigningKeyTx(ctx, tx, contributor, key))
			}}, nil
		},
	}.RegisterRoutes(r)
	drivers.StandingHandler{
		Pool: d.Pool, Now: time.Now, Count: visits.Month,
		Session: func(ctx context.Context, family, access string) (string, error) {
			owner, err := d.Accounts.ValidateAccess(ctx, family, access)
			return owner, driverAuthError(err)
		},
		// Thirty screens at once, then one every ten seconds per account.
		Reads: readlimit.NewAllowance[string](30, 10*time.Second, nil),
	}.RegisterRoutes(r)
}

func driverAuthError(err error) error {
	if errors.Is(safetyGuardError(err), safetyhttp.ErrGuardRefused) {
		return drivers.ErrUnauthorized
	}
	return err
}
