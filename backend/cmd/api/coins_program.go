package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	coinsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	coinshttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters/http"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	directorydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	subscriptionhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters/http"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// coinsHourlyCommands bounds the signed coins commands of one account.
const coinsHourlyCommands = 30

// newCoins builds Abastevo Coins (docs/product/community/coins.md). premium
// is the subscription store, which gives and reads the Premium time.
func newCoins(pool *pgxpool.Pool, premium coinsapp.Premium, enabled bool, fixDistance func(ctx context.Context, stationID string, lon, lat float64) (float64, error)) *coinsapp.Service {
	return &coinsapp.Service{
		Store: coinsadapters.NewStore(pool, premium), Enabled: enabled,
		TermsVersion: coinsdomain.CurrentTermsVersion, Clock: time.Now, NewID: newUUID,
		// Unlike the proximity evidence of a price, the band accepts every
		// quality of pin that the directory projects (B-BR-COIN-03).
		Distance: func(ctx context.Context, stationID string, latitude, longitude float64) (float64, bool, error) {
			meters, err := fixDistance(ctx, stationID, longitude, latitude)
			if errors.Is(err, directorydomain.ErrUnknownStation) {
				return 0, false, nil
			}
			return meters, err == nil, err
		},
	}
}

// coinsPresence is the community port of B-BR-COIN-03. The log says only that
// a band failed: no station, account or position.
func coinsPresence(service *coinsapp.Service, logger *telemetry.Logger) func(context.Context, communityapp.PresenceCheck) string {
	return func(ctx context.Context, check communityapp.PresenceCheck) string {
		band, err := service.Presence(ctx, check.ContributorID, check.StationID, coinsapp.Position{
			Fix:      coinsdomain.Fix{Verified: check.Verified, AccuracyM: check.AccuracyM},
			Latitude: check.Latitude, Longitude: check.Longitude,
		})
		if err != nil {
			logger.Warn(ctx, "coins.presence-failed", "a photo receipt has no presence band")
		}
		return string(band)
	}
}

// coinsHTTP reuses the session and signature checks of the Premium routes.
func coinsHTTP(service *coinsapp.Service, premium subscriptionhttp.Handler, pool *pgxpool.Pool) coinshttp.Handler {
	limiter := identityadapters.NewLimiter(pool, identitydomain.QuotaPolicy{
		Version: 1,
		Ops: map[string]identitydomain.OperationQuota{identitydomain.OperationWrite: {
			Limit: coinsHourlyCommands, Window: time.Hour,
		}},
	})
	return coinshttp.Handler{
		Service: service,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			account, err := premium.Sessions(ctx, family, access)
			return account, coinsProofError(err)
		},
		SignedOwner: func(r *http.Request, accountID string) (string, string, error) {
			contributor, key, err := premium.SignedOwner(r, accountID)
			return contributor, key, coinsProofError(err)
		},
		Quota: func(ctx context.Context, accountID string) error {
			digest := sha256.Sum256([]byte("coins-command-hourly:" + accountID))
			_, err := limiter.Check(ctx, hex.EncodeToString(digest[:]), identitydomain.OperationWrite)
			var denied *identityadapters.QuotaError
			if errors.As(err, &denied) {
				return &coinshttp.QuotaError{RetryAfter: denied.RetryAfter}
			}
			if err != nil {
				return coinsdomain.ErrUnavailable
			}
			return nil
		},
	}
}

// coinsProofError keeps a refused proof apart from an outage, which must not
// sign the driver out.
func coinsProofError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, subscriptiondomain.ErrUnauthorized):
		return coinsdomain.ErrUnauthorized
	default:
		return coinsdomain.ErrUnavailable
	}
}
