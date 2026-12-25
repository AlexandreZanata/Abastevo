package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	roadcosthttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/inmet"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/go-chi/chi/v5"
)

// registerRoadCosts serves the reviewed toll, freight and vehicle data. The
// returned service feeds the paid API; it is nil when
// ANPFUEL_ROAD_COSTS_ENABLED=false, which also stops the INMET calls.
func registerRoadCosts(r chi.Router, cfg config.Config, logger *telemetry.Logger) (*roadcost.Service, error) {
	if !cfg.RoadCostsEnabled {
		return nil, nil
	}
	service, err := roadcost.New(snapshot.Files)
	if err != nil {
		return nil, fmt.Errorf("api: road costs: %w", err)
	}
	roadcosthttp.Handler{
		Service: service,
		Weather: &roadcost.Weather{Source: inmet.New(), Now: time.Now, Trouble: func(ctx context.Context, err error) {
			logger.Warn(ctx, "road-costs.weather-source", "the last good weather alerts stay", slog.String("error", jobs.SafeError(err)))
		}},
	}.RegisterRoutes(r)
	return service, nil
}
