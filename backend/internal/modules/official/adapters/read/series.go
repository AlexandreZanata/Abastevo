package read

import (
	"context"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/jackc/pgx/v5/pgtype"
)

var _ application.CityWeekSeriesReader = (*ExportReader)(nil)

// seriesWeeksCTE picks one current published revision with city figures for
// each calendar week. $1 is the last survey day, $2 the number of calendar weeks.
const seriesWeeksCTE = `
WITH current AS (
    SELECT DISTINCT ON (c.survey_start) c.survey_start, c.survey_end, c.revision_id
    FROM official_current_revisions AS c
    JOIN official_revisions AS r ON r.id = c.revision_id
    WHERE r.status = 'published' AND c.survey_end <= $1::text::date
        AND EXISTS (SELECT 1 FROM official_city_week_sources AS s WHERE s.revision_id = c.revision_id)
    ORDER BY c.survey_start, c.survey_end DESC
), weeks AS (
    SELECT * FROM current
    WHERE survey_start > (SELECT max(survey_start) FROM current) - $2::int * 7
)
`

// seriesWeeksSQL lists the weeks that the series reads.
const seriesWeeksSQL = seriesWeeksCTE + `SELECT survey_start, survey_end, revision_id::text FROM weeks ORDER BY survey_start`

// cityWeekSeriesSQL sums the city averages of the current published revisions.
// It is here and not in sqlc because sqlc keeps every row in memory, and two
// years of the whole country are hundreds of thousands of them.
// A city has one row per week, fuel and unit already, so only the states and
// Brazil are summed: the first two digits of a municipality code are the state.
// The "C" collation makes the one large sort cheap.
const cityWeekSeriesSQL = seriesWeeksCTE + `SELECT 2 AS level, m.municipality_code COLLATE "C" AS area,
    m.fuel_product COLLATE "C" AS fuel_product, m.unit COLLATE "C" AS unit,
    w.survey_start, w.survey_end, m.station_count::bigint,
    m.sum_milli_brl, m.min_milli_brl, m.max_milli_brl
FROM weeks AS w
JOIN official_city_weeks AS m ON m.revision_id = w.revision_id
UNION ALL
SELECT 1 - GROUPING(left(m.municipality_code, 2)),
    COALESCE(left(m.municipality_code, 2), '') COLLATE "C",
    m.fuel_product COLLATE "C", m.unit COLLATE "C",
    w.survey_start, w.survey_end, sum(m.station_count)::bigint,
    sum(m.sum_milli_brl)::bigint, min(m.min_milli_brl), max(m.max_milli_brl)
FROM weeks AS w
JOIN official_city_weeks AS m ON m.revision_id = w.revision_id
GROUP BY w.survey_start, w.survey_end, m.fuel_product, m.unit,
    ROLLUP (left(m.municipality_code, 2))
ORDER BY level, area, fuel_product, unit, survey_start`

// CityWeekSeries implements application.CityWeekSeriesReader. Run it in the
// read-only transaction of the export to see the revisions that it pins.
func (r *ExportReader) CityWeekSeries(ctx context.Context, toSurvey string, weeks int, yield func(application.SeriesPoint) error) error {
	if err := application.ValidateSeries(toSurvey, weeks); err != nil {
		return err
	}
	rows, err := r.db.Query(ctx, cityWeekSeriesSQL, toSurvey, weeks)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p application.SeriesPoint
		var start, end pgtype.Date
		if err := rows.Scan(&p.Level, &p.Area, &p.FuelProduct, &p.Unit, &start, &end,
			&p.Stations, &p.SumMilli, &p.MinMilli, &p.MaxMilli); err != nil {
			return err
		}
		p.SurveyStart, p.SurveyEnd = dateString(start), dateString(end)
		if err := yield(p); err != nil {
			return err
		}
	}
	return rows.Err()
}

// SeriesWeeks implements application.CityWeekSeriesReader.
func (r *ExportReader) SeriesWeeks(ctx context.Context, toSurvey string, weeks int) ([]application.SeriesWeek, error) {
	if err := application.ValidateSeries(toSurvey, weeks); err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, seriesWeeksSQL, toSurvey, weeks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []application.SeriesWeek
	for rows.Next() {
		var w application.SeriesWeek
		var start, end pgtype.Date
		if err := rows.Scan(&start, &end, &w.RevisionID); err != nil {
			return nil, err
		}
		w.SurveyStart, w.SurveyEnd = dateString(start), dateString(end)
		out = append(out, w)
	}
	return out, rows.Err()
}
