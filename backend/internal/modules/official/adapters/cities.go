package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// CitySnapshot is what one official sheet says about its cities.
type CitySnapshot struct {
	SourceChecksum string
	Weeks          []domain.CityWeek
	// Sellers counts the sellers of the sheet, CitySellers those of each city.
	Sellers     int
	CitySellers map[string]int
	// Stations maps a directory station to its municipality code.
	Stations map[string]string
	// UnknownRows counts rows whose city is not in the IBGE table.
	UnknownRows int
}

// AttachCities stores the averages of a week that was published before they
// existed. It returns false when the week already has them, or when a corrected
// sheet has taken its place: that one brought its own.
func (im *Importer) AttachCities(ctx context.Context, revisionID string, cities CitySnapshot) (bool, error) {
	revUUID, err := mustUUID(revisionID)
	if err != nil {
		return false, domain.ErrUnknownRevision
	}
	head, err := official.New(im.pool).GetRevision(ctx, revUUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrUnknownRevision
	}
	if err != nil {
		return false, err
	}
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The same first lock as a publication of this week.
	if err := lockSurveyWindow(ctx, tx, head.SurveyStart.Time, head.SurveyEnd.Time); err != nil {
		return false, err
	}
	q := official.New(tx)
	rev, err := q.LockRevision(ctx, revUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, domain.ErrUnknownRevision
		}
		return false, err
	}
	if rev.Status != domain.RevisionPublished {
		return false, fmt.Errorf("adapters: revision %s is %s, not published", revisionID, rev.Status)
	}
	if current, found, err := currentPointer(ctx, q, rev); err != nil || !found || current != revUUID {
		return false, err
	}
	if done, err := q.RevisionHasCityWeeks(ctx, revUUID); err != nil || done {
		return false, err
	}
	// Only the weekly import published weeks without averages, and it lists every
	// seller in the directory.
	if err := storeCities(ctx, q, rev, cities, false); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func storeCities(ctx context.Context, q *official.Queries, rev official.OfficialRevision, cities CitySnapshot, unlisted bool) error {
	created, err := q.CreateCityWeekSource(ctx, official.CreateCityWeekSourceParams{
		RevisionID: rev.ID, SourceChecksum: cities.SourceChecksum, UnknownCityRows: int32(cities.UnknownRows),
		HasUnlisted: unlisted, Sellers: int32(cities.Sellers),
	})
	if err := checkedRows(created, err, "create city averages"); err != nil {
		return err
	}
	weeks := official.InsertCityWeeksParams{RevisionID: rev.ID}
	for _, week := range cities.Weeks {
		weeks.MunicipalityCodes = append(weeks.MunicipalityCodes, week.MunicipalityCode)
		weeks.FuelProducts = append(weeks.FuelProducts, week.Product)
		weeks.Units = append(weeks.Units, week.Unit)
		weeks.StationCounts = append(weeks.StationCounts, int32(week.Stations))
		weeks.ObservationCounts = append(weeks.ObservationCounts, int32(week.Observations))
		weeks.Sums = append(weeks.Sums, week.SumMilli)
		weeks.Minimums = append(weeks.Minimums, week.MinMilli)
		weeks.Maximums = append(weeks.Maximums, week.MaxMilli)
	}
	if _, err := q.InsertCityWeeks(ctx, weeks); err != nil {
		return err
	}
	places := official.InsertCityWeekStationsParams{RevisionID: rev.ID}
	for code, sellers := range cities.CitySellers {
		places.MunicipalityCodes = append(places.MunicipalityCodes, code)
		places.SellerCounts = append(places.SellerCounts, int32(sellers))
	}
	for station, code := range cities.Stations {
		id, err := mustUUID(station)
		if err != nil {
			return err
		}
		places.StationIds, places.StationCodes = append(places.StationIds, id), append(places.StationCodes, code)
	}
	_, err = q.InsertCityWeekStations(ctx, places)
	return err
}

// ComparisonRefresh reports one refresh of the comparisons.
type ComparisonRefresh struct{ Stored, Removed int64 }

// RefreshComparisons builds the comparison of every surveyed station again from
// the published weeks (B-BR-HIST-07). Readers see the old or the new rows, never
// a mix, and two refreshes wait for each other.
func (im *Importer) RefreshComparisons(ctx context.Context) (ComparisonRefresh, error) {
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return ComparisonRefresh{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A year of prices took 3.6 seconds on one processor (docs/operations/capacity.md).
	// It sorts a million rows: the 4 MB of the server send them to the disk, 32 MB
	// take a third less work and at most 190 MB of memory while it runs. 64 MB
	// change the plan and take more.
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '60s'; SET LOCAL work_mem = '32MB'"); err != nil {
		return ComparisonRefresh{}, err
	}
	q := official.New(tx)
	if err := q.LockPriceComparisons(ctx); err != nil {
		return ComparisonRefresh{}, err
	}
	row, err := q.RefreshPriceComparisons(ctx, domain.MinCityStations)
	if err != nil {
		return ComparisonRefresh{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ComparisonRefresh{}, err
	}
	return ComparisonRefresh{Stored: row.Kept, Removed: row.Removed}, nil
}
