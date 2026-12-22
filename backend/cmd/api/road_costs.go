package main

import (
	"fmt"
	"time"

	roadcosthttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/inmet"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
)

// registerRoadCosts serves the reviewed toll, freight and vehicle data. The
// returned service feeds the paid API; it is nil when
// ANPFUEL_ROAD_COSTS_ENABLED=false, which also stops the INMET calls.
func registerRoadCosts(r chi.Router, cfg config.Config) (*roadcost.Service, error) {
	if !cfg.RoadCostsEnabled {
		return nil, nil
	}
	service, err := roadcost.New(snapshot.Files)
	if err != nil {
		return nil, fmt.Errorf("api: road costs: %w", err)
	}
	roadcosthttp.Handler{
		Service: service,
		Weather: &roadcost.Weather{Source: inmet.New(), Now: time.Now},
	}.RegisterRoutes(r)
	return service, nil
}
