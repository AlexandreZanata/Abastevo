package read

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// ResolveRankingRevision resolves the current published revision for one ANP
// survey week, or for the latest survey when no week is given. This is the
// cheap freshness check the HTTP cache performs on every request before serving
// a cached page.
func (r *Reader) ResolveRankingRevision(ctx context.Context, surveyWeekStart string) (application.RankingRevision, error) {
	var revision official.CurrentRankingRevisionRow
	var err error
	if surveyWeekStart == "" {
		var latest official.LatestRankingRevisionRow
		latest, err = official.New(r.pool).LatestRankingRevision(ctx)
		revision = official.CurrentRankingRevisionRow(latest)
	} else {
		week, parseErr := time.Parse("2006-01-02", surveyWeekStart)
		if parseErr != nil {
			return application.RankingRevision{}, application.ErrInvalidFilter
		}
		revision, err = official.New(r.pool).CurrentRankingRevision(ctx, pgtype.Date{Time: week, Valid: true})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return application.RankingRevision{}, application.ErrRankingUnavailable
	}
	if err != nil {
		return application.RankingRevision{}, err
	}
	return application.RankingRevision{
		RevisionID:      uuidString(revision.ID),
		SurveyWeekStart: dateString(revision.SurveyStart),
		SurveyWeekEnd:   dateString(revision.SurveyEnd),
		PublishedAt:     rankingPublishedAt(revision.PublishedAt),
		SourceURL:       revision.SourceUrl,
		SourceChecksum:  revision.SourceChecksum,
		Unlisted:        revision.HasUnlisted,
	}, nil
}

// ReadRankingAt reads only the resolved revision's latest observation per
// station. It never writes an aggregate/projection: a corrected revision is
// visible as soon as the current pointer switches. q.After is an optional
// keyset position already decoded from a sealed cursor.
func (r *Reader) ReadRankingAt(ctx context.Context, q application.RankingQuery, revision application.RankingRevision) (application.RankingData, error) {
	revUUID, err := mustUUID(revision.RevisionID)
	if err != nil {
		return application.RankingData{}, application.ErrInvalidFilter
	}
	scoped := rankingQueries{official.New(r.pool)}
	uf, municipality := rankingGeographyFilters(q)
	read := func(ctx context.Context) (rankingCoverage, error) {
		if revision.Unlisted {
			return scoped.sheetCoverage(ctx, q, revUUID)
		}
		return scoped.coverage(ctx, q, revUUID)
	}
	var coverage rankingCoverage
	// One municipality is cheap to read; a state costs as much as the country.
	if r.coverage != nil && municipality == "" {
		coverage, err = r.coverage.get(ctx, rankingCoverageKey{
			revision: revision.RevisionID, fuel: q.Product.Fuel, unit: q.Product.Unit, uf: uf,
		}, read)
	} else {
		coverage, err = read(ctx)
	}
	if err != nil {
		return application.RankingData{}, err
	}
	data := application.RankingData{
		Revision:              revision,
		Municipalities:        coverage.municipalities,
		SourceStations:        coverage.sourceStations,
		SourceObservations:    coverage.sourceObservations,
		UnlocatedObservations: coverage.unlocatedObservations,
	}
	if q.Metric.Kind == "OBSERVATION_PRICE" {
		hasAfter := q.After != nil
		var afterAmount int64
		var afterID pgtype.UUID
		if hasAfter {
			afterAmount = q.After.AmountMilliBrl
			afterID, err = mustUUID(q.After.StationID)
			if err != nil {
				return application.RankingData{}, application.ErrInvalidFilter
			}
		}
		rows, err := scoped.rankingStationObservations(ctx, official.RankingStationObservationsParams{
			Uf:               uf,
			MunicipalityCode: municipality,
			HasAfter:         hasAfter,
			SortAsc:          q.Metric.Sort == "ASC",
			AfterAmount:      afterAmount,
			AfterID:          afterID,
			LimitPlusOne:     int32(q.Limit + 1),
			RevisionID:       revUUID,
			FuelProduct:      q.Product.Fuel,
			Unit:             q.Product.Unit,
		})
		if err != nil {
			return application.RankingData{}, err
		}
		data.Stations = make([]application.StationObservationRow, 0, len(rows))
		for _, row := range rows {
			data.Stations = append(data.Stations, application.StationObservationRow{
				StationID:        uuidString(row.StationID),
				Name:             kernel.PublicStationName(row.DisplayName, ""),
				AmountMilliBrl:   row.AmountMilliBrl,
				CollectedOn:      dateString(row.CollectedOn),
				State:            optionalText(row.State),
				MunicipalityCode: optionalText(row.MunicipalityCode),
			})
		}
	}
	return data, nil
}

func rankingGeographyFilters(q application.RankingQuery) (uf, municipality string) {
	switch q.Geography.Level {
	case "STATE":
		return q.Geography.UF, ""
	case "MUNICIPALITY":
		return q.Geography.UF, q.Geography.IBGECode
	default:
		return "", ""
	}
}

func rankingPublishedAt(value pgtype.Timestamptz) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339)
}

func optionalText(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	text := value.String
	return &text
}

// rankingQueries picks the cheapest query for the geography; every form
// returns the same rows.
type rankingQueries struct{ q *official.Queries }

// coverage reads what a ranking says about its whole geography.
func (s rankingQueries) coverage(ctx context.Context, q application.RankingQuery, revision pgtype.UUID) (rankingCoverage, error) {
	uf, municipality := rankingGeographyFilters(q)
	aggregates, err := s.rankingMunicipalityAggregates(ctx, official.RankingMunicipalityAggregatesParams{
		Uf:               uf,
		MunicipalityCode: municipality,
		RevisionID:       revision,
		FuelProduct:      q.Product.Fuel,
		Unit:             q.Product.Unit,
	})
	if err != nil {
		return rankingCoverage{}, err
	}
	out := rankingCoverage{municipalities: make([]application.MunicipalityAggregate, 0, len(aggregates))}
	for _, row := range aggregates {
		out.municipalities = append(out.municipalities, application.MunicipalityAggregate{
			State:            row.State.String,
			MunicipalityCode: row.MunicipalityCode.String,
			SumMilliBrl:      row.SumMilliBrl,
			ObservationCount: row.ObservationCount,
			MinMilliBrl:      row.MinMilliBrl,
			MaxMilliBrl:      row.MaxMilliBrl,
		})
	}
	out.sourceStations, err = s.rankingSourceStations(ctx, official.RankingSourceStationsParams{
		RevisionID:       revision,
		Uf:               uf,
		MunicipalityCode: municipality,
	})
	if err != nil {
		return rankingCoverage{}, err
	}
	out.sourceObservations, err = s.rankingSourceObservations(ctx, official.RankingSourceObservationsParams{
		RevisionID:       revision,
		FuelProduct:      q.Product.Fuel,
		Unit:             q.Product.Unit,
		Uf:               uf,
		MunicipalityCode: municipality,
	})
	if err != nil {
		return rankingCoverage{}, err
	}
	if q.Geography.Level == "COUNTRY" {
		out.unlocatedObservations, err = s.q.RankingUnlocatedObservations(ctx, official.RankingUnlocatedObservationsParams{
			RevisionID:  revision,
			FuelProduct: q.Product.Fuel,
			Unit:        q.Product.Unit,
		})
		if err != nil {
			return rankingCoverage{}, err
		}
	}
	return out, nil
}

// sheetCoverage is coverage for a week with sellers out of the directory: it
// reads the averages counted from the whole sheet (B-BR-HIST-04). Such a week is
// stored only with its averages.
func (s rankingQueries) sheetCoverage(ctx context.Context, q application.RankingQuery, revision pgtype.UUID) (rankingCoverage, error) {
	uf, municipality := rankingGeographyFilters(q)
	first, last := "0000000", "9999999"
	if uf != "" {
		state, ok := municipalities.StateCode(uf)
		if !ok {
			return rankingCoverage{}, nil
		}
		first, last = state+"00000", state+"99999"
	}
	if municipality != "" {
		if municipality < first || municipality > last {
			return rankingCoverage{}, nil
		}
		first, last = municipality, municipality
	}
	rows, err := s.q.RankingCityWeeks(ctx, official.RankingCityWeeksParams{
		RevisionID: revision, FirstCode: first, LastCode: last, FuelProduct: q.Product.Fuel, Unit: q.Product.Unit,
	})
	if err != nil {
		return rankingCoverage{}, err
	}
	out := rankingCoverage{municipalities: make([]application.MunicipalityAggregate, 0, len(rows))}
	for _, row := range rows {
		city, _ := municipalities.ByCode(row.MunicipalityCode)
		out.sourceObservations += int64(row.ObservationCount)
		out.municipalities = append(out.municipalities, application.MunicipalityAggregate{
			State: city.UF, MunicipalityCode: row.MunicipalityCode, SumMilliBrl: row.SumMilliBrl,
			ObservationCount: int64(row.StationCount), MinMilliBrl: row.MinMilliBrl, MaxMilliBrl: row.MaxMilliBrl,
		})
	}
	sort.SliceStable(out.municipalities, func(i, j int) bool { return out.municipalities[i].State < out.municipalities[j].State })
	out.sourceStations, err = s.q.RankingCityWeekSellers(ctx, official.RankingCityWeekSellersParams{
		RevisionID: revision, FirstCode: first, LastCode: last, Country: uf == "" && municipality == "",
	})
	return out, err
}

func (s rankingQueries) rankingMunicipalityAggregates(ctx context.Context, p official.RankingMunicipalityAggregatesParams) ([]official.RankingMunicipalityAggregatesRow, error) {
	if p.MunicipalityCode == "" {
		return s.q.RankingMunicipalityAggregates(ctx, p)
	}
	rows, err := s.q.RankingMunicipalityAggregatesIn(ctx, official.RankingMunicipalityAggregatesInParams{
		MunicipalityCode: p.MunicipalityCode, Uf: p.Uf, RevisionID: p.RevisionID, FuelProduct: p.FuelProduct, Unit: p.Unit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]official.RankingMunicipalityAggregatesRow, len(rows))
	for i, row := range rows {
		out[i] = official.RankingMunicipalityAggregatesRow(row)
	}
	return out, nil
}

func (s rankingQueries) rankingSourceStations(ctx context.Context, p official.RankingSourceStationsParams) (int64, error) {
	if p.MunicipalityCode == "" && p.Uf == "" {
		return s.q.RankingSourceStationsAll(ctx, p.RevisionID)
	}
	if p.MunicipalityCode == "" {
		return s.q.RankingSourceStations(ctx, p)
	}
	return s.q.RankingSourceStationsIn(ctx, official.RankingSourceStationsInParams{
		MunicipalityCode: p.MunicipalityCode, Uf: p.Uf, RevisionID: p.RevisionID,
	})
}

func (s rankingQueries) rankingSourceObservations(ctx context.Context, p official.RankingSourceObservationsParams) (int64, error) {
	if p.MunicipalityCode == "" && p.Uf == "" {
		return s.q.RankingSourceObservationsAll(ctx, official.RankingSourceObservationsAllParams{
			RevisionID: p.RevisionID, FuelProduct: p.FuelProduct, Unit: p.Unit,
		})
	}
	if p.MunicipalityCode == "" {
		return s.q.RankingSourceObservations(ctx, p)
	}
	return s.q.RankingSourceObservationsIn(ctx, official.RankingSourceObservationsInParams{
		MunicipalityCode: p.MunicipalityCode, Uf: p.Uf, RevisionID: p.RevisionID, FuelProduct: p.FuelProduct, Unit: p.Unit,
	})
}

func (s rankingQueries) rankingStationObservations(ctx context.Context, p official.RankingStationObservationsParams) ([]official.RankingStationObservationsRow, error) {
	if p.MunicipalityCode == "" {
		return s.q.RankingStationObservations(ctx, p)
	}
	rows, err := s.q.RankingStationObservationsIn(ctx, official.RankingStationObservationsInParams{
		MunicipalityCode: p.MunicipalityCode, Uf: p.Uf, HasAfter: p.HasAfter, SortAsc: p.SortAsc, AfterAmount: p.AfterAmount,
		AfterID: p.AfterID, LimitPlusOne: p.LimitPlusOne, RevisionID: p.RevisionID, FuelProduct: p.FuelProduct, Unit: p.Unit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]official.RankingStationObservationsRow, len(rows))
	for i, row := range rows {
		out[i] = official.RankingStationObservationsRow(row)
	}
	return out, nil
}
