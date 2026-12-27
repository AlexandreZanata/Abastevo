package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
)

// RegistryCanonicalizer implements registry.Canonicalizer over the
// canonical repository: stable UUIDs via ResolveCNPJ (concurrent
// callers converge), reviewed points through the location-revision
// chain, explicit status projections. It never merges distinct CNPJs
// and never invents prices.
type RegistryCanonicalizer struct {
	Repo *Repository
}

var _ registry.Canonicalizer = RegistryCanonicalizer{}

func (c RegistryCanonicalizer) ResolveStation(ctx context.Context, cnpj, display string, address map[string]string) (string, error) {
	station, err := c.Repo.ResolveCNPJ(ctx, cnpj, display, address)
	if err != nil {
		return "", err
	}
	return station.ID, nil
}

func (c RegistryCanonicalizer) RecordReviewedPoint(ctx context.Context, stationID string, lat, lon float64, sourceRef string) error {
	rev, err := c.Repo.RecordLocation(ctx, domain.LocationRevision{
		StationID:       stationID,
		PointWKT:        fmt.Sprintf("POINT(%f %f)", lon, lat),
		Quality:         "reviewed",
		Provider:        "registry-api",
		SourceReference: sourceRef,
	})
	if err != nil {
		return err
	}
	_, err = c.Repo.ProjectLocation(ctx, stationID, rev.ID)
	return err
}

// SetStatus takes the station before it delists it, so an operator who puts it
// back at the same time decides before or after the run and never in the middle
// (B-BR-D14). A run that authorises the station has nothing to meet: it lists
// nobody again.
func (c RegistryCanonicalizer) SetStatus(ctx context.Context, stationID, status, runID string) error {
	station, err := mustUUID(stationID)
	if err != nil {
		return err
	}
	run, err := mustUUID(runID)
	if err != nil {
		return err
	}
	change := directory.UpdateStationStatusParams{ID: station, Status: status, RunID: run}
	if status == "active" {
		_, err = directory.New(c.Repo.pool).UpdateStationStatus(ctx, change)
		return err
	}
	return pgx.BeginFunc(ctx, c.Repo.pool, func(tx pgx.Tx) error {
		q := directory.New(tx)
		if _, err := q.LockStationStatus(ctx, station); err != nil {
			return err
		}
		_, err := q.UpdateStationStatus(ctx, change)
		return err
	})
}

// SetInitialLocality fills source-backed locality without overwriting conflicting
// canonical evidence: that is registry.ErrLocalityConflict for the importer.
func (c RegistryCanonicalizer) SetInitialLocality(ctx context.Context, stationID, municipality, state string) error {
	uid, err := mustUUID(stationID)
	if err != nil {
		return err
	}
	_, err = directory.New(c.Repo.pool).SetInitialRegistryLocality(ctx, directory.SetInitialRegistryLocalityParams{
		ID: uid, MunicipalityCode: pgtype.Text{String: municipality, Valid: true}, State: pgtype.Text{String: state, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return registry.ErrLocalityConflict
	}
	if err != nil {
		return fmt.Errorf("registry: locality projection unavailable: %w", err)
	}
	return nil
}
