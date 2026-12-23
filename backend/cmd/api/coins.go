package main

import (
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
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/backoffice"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// coinsEnabled waits for ANPFUEL_COINS_ENABLED (B-BR-COIN-19): until the
// configuration carries that switch, the missions show no amount.
const coinsEnabled = false

// registerCommunityMissions serves the city goal, the missions, the monthly
// ranking and the station guardian (B-BR-COIN-21..24). They work with the coin
// program on or off.
func registerCommunityMissions(r chi.Router, pool *pgxpool.Pool, cursorSecret []byte) {
	missions := communityhttp.MissionsHandler{Reads: communityread.NewReader(pool), Secrets: cursorSecret, Now: time.Now, Week: coinsdomain.WeekBounds}
	if coinsEnabled {
		amount := coinsdomain.CoinsStaleStation
		missions.Coins = &amount
	}
	missions.RegisterRoutes(r)
	titles := coinsadapters.NewStore(pool, nil)
	drivers.MonthlyHandler{Pool: pool, Now: time.Now, ShowsGuardian: titles.ShowsGuardian}.RegisterRoutes(r)
}

// addCoinReviews connects the review of coin visits to the backoffice
// (B-BR-COIN-11, -13). It works with the program off: visits already made
// still need a decision.
func addCoinReviews(screens *backoffice.Suite, pool *pgxpool.Pool, storage *config.R2Config) {
	screens.Coins = &coinsapp.Service{Store: coinsadapters.NewStore(pool, subscriptionadapters.NewStore(pool)), Enabled: coinsEnabled, NewID: jobs.NewUUIDv4}
	if storage != nil {
		screens.CoinPhotos = evidenceadapters.CapturePhotos{Pool: pool, Objects: evidencephotos.Storage{Config: storage}}
	}
}
