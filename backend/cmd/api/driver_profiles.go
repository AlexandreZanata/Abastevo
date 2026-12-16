package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/driverphotos"
	drivers "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	safetyhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/safety/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

func registerDriverProfiles(r chi.Router, d safetyDeps, cfg *config.R2Config) {
	drivers.Handler{
		Store: drivers.Store{Pool: d.Pool, Photos: driverphotos.Storage{Config: cfg}},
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
}

func driverAuthError(err error) error {
	if errors.Is(safetyGuardError(err), safetyhttp.ErrGuardRefused) {
		return drivers.ErrUnauthorized
	}
	return err
}
