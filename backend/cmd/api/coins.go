package main

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/evidencephotos"
	coinsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/http"
	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	drivers "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/backoffice"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// registerCommunityMissions serves the city goal, the missions, the monthly
// ranking and the station guardian (B-BR-COIN-21..24). They answer with the coin
// program on or off; enabled lets the missions state the amount and the
// stations name a guardian. visits is the count of the month that the own place
// of an account uses too.
func registerCommunityMissions(r chi.Router, pool *pgxpool.Pool, cursorSecret []byte, enabled bool, visits *drivers.Tally) {
	missions := communityhttp.MissionsHandler{Reads: communityread.NewReader(pool), Secrets: cursorSecret, Now: time.Now, Week: coinsdomain.WeekBounds}
	if enabled {
		amount := coinsdomain.CoinsStaleStation
		missions.Coins = &amount
	}
	missions.RegisterRoutes(r)
	shows := func(context.Context, string) (bool, error) { return false, nil }
	if enabled {
		shows = coinsadapters.NewStore(pool, nil).ShowsGuardian
	}
	drivers.MonthlyHandler{Pool: pool, Now: time.Now, Count: visits.Month, ShowsGuardian: shows}.RegisterRoutes(r)
}

// addCoinReviews connects the review of coin visits to the backoffice
// (B-BR-COIN-11, -13). It works with the program off: visits already made
// still need a decision.
func addCoinReviews(screens *backoffice.Suite, coins *coinsapp.Service, pool *pgxpool.Pool, storage *config.R2Config) {
	screens.Coins = coins
	if storage != nil {
		screens.CoinPhotos = evidenceadapters.CapturePhotos{Pool: pool, Objects: evidencephotos.Storage{Config: storage}}
	}
}
