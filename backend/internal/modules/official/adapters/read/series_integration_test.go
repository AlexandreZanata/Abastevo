//go:build integration

package read

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

type seriesCity struct {
	code, fuel, unit  string
	stations          int64
	sum, lowest, high int64
}

type seriesKey struct {
	level                  application.SeriesLevel
	area, fuel, unit, week string
}

type seriesFigures struct{ stations, sum, lowest, high int64 }

var seriesNewest = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC) // A Sunday.

func seriesWeek(age int) time.Time { return seriesNewest.AddDate(0, 0, -7*age) }

func seriesUUID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// seedSeriesRevision stores one revision of the week of this age. A current one
// takes the pointer of its window.
func seedSeriesRevision(t *testing.T, pool *pgxpool.Pool, n, age, days int, status string, current bool, cities []seriesCity) {
	t.Helper()
	ctx := t.Context()
	run, revision, start := seriesUUID(n), seriesUUID(100000+n), seriesWeek(age)
	batch := &pgx.Batch{}
	batch.Queue(`INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
		VALUES ($1, 'https://example.test/a.xlsx', $2, '1', 'completed')`, run, run)
	batch.Queue(`INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status)
		VALUES ($1, $2, $3, $4, now(), $5)`, revision, run, start, start.AddDate(0, 0, days), status)
	if current {
		batch.Queue(`INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ($1, $2, $3)`,
			start, start.AddDate(0, 0, days), revision)
	}
	if cities != nil {
		batch.Queue(`INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
			VALUES ($1, 'sum', 3, 100)`, revision)
		for _, c := range cities {
			batch.Queue(`INSERT INTO official_city_weeks (revision_id, municipality_code, fuel_product, unit,
				station_count, observation_count, sum_milli_brl, min_milli_brl, max_milli_brl)
				VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)`, revision, c.code, c.fuel, c.unit, c.stations, c.sum, c.lowest, c.high)
		}
	}
	if err := pool.SendBatch(ctx, batch).Close(); err != nil {
		t.Fatalf("seed revision %d: %v", n, err)
	}
}

// expectSeries adds one week of cities to the expected figures, summing in Go.
func expectSeries(want map[seriesKey]seriesFigures, age int, cities []seriesCity) {
	week := seriesWeek(age).Format("2006-01-02")
	for _, c := range cities {
		for _, key := range []seriesKey{
			{application.SeriesCountry, "", c.fuel, c.unit, week},
			{application.SeriesState, c.code[:2], c.fuel, c.unit, week},
			{application.SeriesCity, c.code, c.fuel, c.unit, week},
		} {
			got, seen := want[key]
			if !seen {
				got.lowest, got.high = c.lowest, c.high
			}
			got.stations += c.stations
			got.sum += c.sum
			got.lowest, got.high = min(got.lowest, c.lowest), max(got.high, c.high)
			want[key] = got
		}
	}
}

func readSeries(t *testing.T, reader application.CityWeekSeriesReader, to string, weeks int) (map[seriesKey]seriesFigures, []seriesKey) {
	t.Helper()
	got, order := map[seriesKey]seriesFigures{}, []seriesKey{}
	err := reader.CityWeekSeries(t.Context(), to, weeks, func(p application.SeriesPoint) error {
		key := seriesKey{p.Level, p.Area, p.FuelProduct, p.Unit, p.SurveyStart}
		if _, twice := got[key]; twice {
			return fmt.Errorf("twice: %+v", key)
		}
		got[key] = seriesFigures{p.Stations, p.SumMilli, p.MinMilli, p.MaxMilli}
		order = append(order, key)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, order
}

func TestCityWeekSeriesEqualsTheSumOfCurrentPublishedWeeks(t *testing.T) {
	pool := freshExportPool(t)
	city := func(code string, stations, price int64) seriesCity {
		return seriesCity{code, "ETHANOL", "L", stations, stations * price, price - 100, price + 100}
	}
	newest := []seriesCity{
		city("5103403", 6, 4000), city("5107909", 4, 3500), city("3550308", 5, 3900),
		{"5103403", "CNG", "M3", 5, 25000, 4800, 5200}, {"5103403", "LPG_P13", "KG_13", 7, 14000, 1900, 2100},
	}
	replaced := []seriesCity{city("5103403", 8, 4100)}
	older := []seriesCity{city("5103403", 5, 4200), city("3550308", 9, 4300)}
	longest := []seriesCity{city("3550308", 5, 3000)}

	seedSeriesRevision(t, pool, 1, 0, 6, "published", true, newest)
	// Week 1 is missing. Week 2 was replaced: only the current revision counts.
	seedSeriesRevision(t, pool, 2, 2, 6, "superseded", false, []seriesCity{city("5103403", 50, 9000)})
	seedSeriesRevision(t, pool, 3, 2, 6, "published", false, []seriesCity{city("5103403", 60, 9100)})
	seedSeriesRevision(t, pool, 4, 2, 6, "published", true, replaced)
	// Unpublished revisions, with or without the pointer, count for nothing.
	seedSeriesRevision(t, pool, 5, 3, 6, "needs-review", true, []seriesCity{city("5103403", 70, 9200)})
	seedSeriesRevision(t, pool, 6, 4, 6, "staging", false, []seriesCity{city("5103403", 80, 9300)})
	// Two current windows of one start date: the one that ends last counts.
	seedSeriesRevision(t, pool, 7, 5, 2, "published", true, []seriesCity{city("5103403", 90, 9400)})
	seedSeriesRevision(t, pool, 8, 5, 6, "published", true, older)
	// A current week whose averages were not counted yet is a gap.
	seedSeriesRevision(t, pool, 9, 6, 6, "published", true, nil)
	seedSeriesRevision(t, pool, 10, 103, 6, "published", true, longest)
	seedSeriesRevision(t, pool, 11, 104, 6, "published", true, []seriesCity{city("5103403", 11, 9500)})

	reader := NewExportReader(pool)
	want := map[seriesKey]seriesFigures{}
	expectSeries(want, 0, newest)
	expectSeries(want, 2, replaced)
	expectSeries(want, 5, older)
	expectSeries(want, 103, longest)
	got, order := readSeries(t, reader, "2026-12-19", application.MaxSeriesWeeks)
	if !maps.Equal(got, want) {
		t.Errorf("series = %v\nwant %v", got, want)
	}
	// The calendar names the same weeks and the revisions behind them.
	calendar, err := reader.SeriesWeeks(t.Context(), "2026-12-19", application.MaxSeriesWeeks)
	if err != nil {
		t.Fatal(err)
	}
	var listed, revisions []string
	for _, w := range calendar {
		listed, revisions = append(listed, w.SurveyStart), append(revisions, w.RevisionID)
	}
	var starts []string
	for _, age := range []int{103, 5, 2, 0} {
		starts = append(starts, seriesWeek(age).Format("2006-01-02"))
	}
	if !slices.Equal(listed, starts) || !slices.Equal(revisions, []string{seriesUUID(100010), seriesUUID(100008), seriesUUID(100004), seriesUUID(100001)}) {
		t.Errorf("calendar = %+v", calendar)
	}
	// Brazil, states, cities; inside one place and fuel the weeks grow.
	for i := 1; i < len(order); i++ {
		a, b := order[i-1], order[i]
		before := fmt.Sprintf("%d|%s|%s|%s|%s", a.level, a.area, a.fuel, a.unit, a.week)
		if after := fmt.Sprintf("%d|%s|%s|%s|%s", b.level, b.area, b.fuel, b.unit, b.week); before >= after {
			t.Errorf("order: %s before %s", before, after)
		}
	}
	// The same figures, summed by SQL that shares nothing with the query.
	var stations, sum int64
	if err := pool.QueryRow(t.Context(), `SELECT sum(station_count), sum(sum_milli_brl) FROM official_city_weeks
		WHERE fuel_product = 'ETHANOL' AND revision_id = $1`, seriesUUID(100001)).Scan(&stations, &sum); err != nil {
		t.Fatal(err)
	}
	brazil := got[seriesKey{application.SeriesCountry, "", "ETHANOL", "L", "2026-12-13"}]
	if brazil.stations != stations || brazil.sum != sum || stations != 15 {
		t.Errorf("Brazil = %+v, SQL says %d and %d", brazil, stations, sum)
	}

	// An export of an older week sees nothing newer, and its window moves with it.
	past := map[seriesKey]seriesFigures{}
	expectSeries(past, 5, older)
	if got, _ := readSeries(t, reader, seriesWeek(5).AddDate(0, 0, 6).Format("2006-01-02"), 2); !maps.Equal(got, past) {
		t.Errorf("series of an older export = %v\nwant %v", got, past)
	}
}

func TestCityWeekSeriesStopsAndRefuses(t *testing.T) {
	pool := freshExportPool(t)
	reader := NewExportReader(pool)
	none := func(application.SeriesPoint) error { t.Error("unexpected point"); return nil }
	if err := reader.CityWeekSeries(t.Context(), "2026-12-19", 104, none); err != nil {
		t.Fatalf("empty history: %v", err)
	}
	if weeks, err := reader.SeriesWeeks(t.Context(), "2026-12-19", 104); err != nil || len(weeks) != 0 {
		t.Fatalf("empty calendar = %v, %v", weeks, err)
	}
	if _, err := reader.SeriesWeeks(t.Context(), "2026-12-19", 0); !errors.Is(err, application.ErrInvalidFilter) {
		t.Errorf("unbounded calendar: %v", err)
	}
	for _, bad := range []struct {
		to    string
		weeks int
	}{{"19/12/2026", 104}, {"2026-12-19", 0}, {"2026-12-19", application.MaxSeriesWeeks + 1}} {
		if err := reader.CityWeekSeries(t.Context(), bad.to, bad.weeks, none); !errors.Is(err, application.ErrInvalidFilter) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	seedSeriesRevision(t, pool, 1, 0, 6, "published", true, []seriesCity{{"5103403", "ETHANOL", "L", 5, 20000, 3900, 4100}})
	stop, calls := errors.New("stop"), 0
	err := reader.CityWeekSeries(t.Context(), "2026-12-19", 104, func(application.SeriesPoint) error { calls++; return stop })
	if !errors.Is(err, stop) || calls != 1 {
		t.Errorf("err = %v after %d points", err, calls)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := reader.CityWeekSeries(cancelled, "2026-12-19", 104, none); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
