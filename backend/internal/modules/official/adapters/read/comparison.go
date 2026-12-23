package read

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// Comparisons implements application.ComparisonReader with one indexed read.
func (r *Reader) Comparisons(ctx context.Context, stationIDs []string) ([]application.ComparisonFacts, error) {
	ids := make([]pgtype.UUID, len(stationIDs))
	for i, id := range stationIDs {
		var err error
		if ids[i], err = mustUUID(id); err != nil {
			return nil, application.ErrBadUUID
		}
	}
	rows, err := official.New(r.pool).StationPriceComparisons(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]application.ComparisonFacts, 0, len(rows))
	for _, row := range rows {
		out = append(out, application.ComparisonFacts{
			StationID: uuidString(row.StationID), Product: row.FuelProduct, Unit: row.Unit, MunicipalityCode: row.MunicipalityCode,
			SurveyStart: row.SurveyStart.Time, SurveyEnd: row.SurveyEnd.Time,
			LastAmountMilli: row.LastAmountMilliBrl, LastSurveyStart: row.LastSurveyStart.Time,
			Weeks:       [3]int{int(row.Weeks4), int(row.Weeks12), int(row.Weeks52)},
			Deviation:   [3]*int64{number(row.Deviation4MilliBrl), number(row.Deviation12MilliBrl), number(row.Deviation52MilliBrl)},
			EarlierMean: [3]*int64{number(row.CityMean4MilliBrl), number(row.CityMean12MilliBrl), number(row.CityMean52MilliBrl)},
			CityMean:    number(row.CityMeanMilliBrl), CityStations: int(row.CityStations.Int32),
		})
	}
	return out, nil
}

func number(n pgtype.Int8) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}
