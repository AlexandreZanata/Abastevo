//go:build integration

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// sheetRow is one line of an invented ANP workbook.
type sheetRow struct {
	seller      int
	city, state string
	price       string
	day         time.Time
}

// sellerCNPJ makes a valid CNPJ from a small number.
func sellerCNPJ(n int) string {
	digits := fmt.Sprintf("%08d0001", 10000000+n)
	for _, weights := range [][]int{{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}, {6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}} {
		sum := 0
		for i, w := range weights {
			sum += int(digits[i]-'0') * w
		}
		check := 11 - sum%11
		if check > 9 {
			check = 0
		}
		digits += fmt.Sprint(check)
	}
	return digits
}

func weekWorkbook(t *testing.T, start time.Time, rows []sheetRow) []byte {
	t.Helper()
	cells := func(number int, values ...string) string {
		out := fmt.Sprintf(`<row r="%d">`, number)
		for i, value := range values {
			out += fmt.Sprintf(`<c r="%c%d" t="str"><v>%s</v></c>`, 'A'+i, number, value)
		}
		return out + `</row>`
	}
	sheet := cells(1, "AGÊNCIA NACIONAL DO PETRÓLEO") + cells(6, "PERÍODO: "+start.Format("02/01/2006")+" A "+start.AddDate(0, 0, 6).Format("02/01/2006")) +
		cells(10, "CNPJ", "MUNICÍPIO", "ESTADO", "PRODUTO", "PREÇO DE REVENDA", "DATA DA COLETA", "UNIDADE DE MEDIDA")
	for i, row := range rows {
		serial := int(row.day.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)
		at := i + 11
		line := cells(at, sellerCNPJ(row.seller), row.city, row.state, "ETANOL", row.price)
		sheet += strings.TrimSuffix(line, `</row>`) + fmt.Sprintf(`<c r="F%d"><v>%d</v></c><c r="G%d" t="str"><v>R$ / litro</v></c></row>`, at, serial, at)
	}
	return replaceSheet(t, fixtureWorkbook(t), `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheet+`</sheetData></worksheet>`)
}

// replaceSheet returns the workbook with another first sheet.
func replaceSheet(t *testing.T, workbook []byte, sheet string) []byte {
	t.Helper()
	in, err := zip.NewReader(bytes.NewReader(workbook), int64(len(workbook)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, file := range in.File {
		part, err := w.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if file.Name == "xl/worksheets/sheet1.xml" {
			_, err = io.WriteString(part, sheet)
		} else if body, openErr := file.Open(); openErr != nil {
			err = openErr
		} else {
			_, err = io.Copy(part, body)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func historyImport(pool *pgxpool.Pool) HistoryImport {
	return HistoryImport{
		Parser:   anp.Parser{Limits: anp.DefaultLimits()},
		Import:   officialadapters.NewImporter(pool),
		Known:    parentdirectory.NewRepository(pool).KnownCNPJs,
		Describe: describeIn(pool),
		DB:       pool,
		Now:      func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	}
}

func knownStation(t *testing.T, pool *pgxpool.Pool, seller int) string {
	t.Helper()
	station, err := parentdirectory.NewRepository(pool).ResolveCNPJ(t.Context(), sellerCNPJ(seller), fmt.Sprintf("Posto %d", seller), nil)
	if err != nil {
		t.Fatal(err)
	}
	return station.ID
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var pastWeek = time.Date(2025, 11, 16, 0, 0, 0, 0, time.UTC) // A Sunday.

// cuiabaWeek has six sellers in one city; only the first two are in the directory.
func cuiabaWeek(start time.Time) []sheetRow {
	day := start.AddDate(0, 0, 2)
	rows := make([]sheetRow, 0, 8)
	for i, price := range []string{"3,900", "4,100", "4,200", "4,200", "4,300", "4,500"} {
		rows = append(rows, sheetRow{i + 1, "CUIABÁ", "MATO GROSSO", price, day})
	}
	return rows
}

func TestHistoryPublishesAWeekWithoutNewStations(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	first, second := knownStation(t, pool, 1), knownStation(t, pool, 2)
	rows := append(cuiabaWeek(pastWeek),
		sheetRow{1, "CUIABÁ", "MATO GROSSO", "3,950", pastWeek.AddDate(0, 0, 2)}, // Another price, same day.
		sheetRow{2, "CUIABÁ", "MATO GROSSO", "9,990", pastWeek.AddDate(0, 0, 9)}, // Outside the week.
		sheetRow{7, "ATLÂNTIDA", "MATO GROSSO", "5,000", pastWeek},               // Not a city.
	)
	for seller := range 200 { // A real sheet: less than one row in a hundred is refused.
		rows = append(rows, sheetRow{100 + seller, "SINOP", "MATO GROSSO", "4,000", pastWeek})
	}
	workbook := weekWorkbook(t, pastWeek, rows)
	history := historyImport(pool)
	for range 2 { // The second run answers without writing.
		if err := history.ImportWeek(ctx, "https://example.test/revendas_lpc-4.xlsx", "sum-1", bytes.NewReader(workbook)); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM official_revisions WHERE status = 'published'":                                                                              1,
		"SELECT count(*) FROM official_station_prices":                                                                                                    2,
		"SELECT count(*) FROM directory_stations":                                                                                                         2,
		"SELECT seller_count FROM official_city_week_stations WHERE municipality_code = '5103403'":                                                        6,
		"SELECT cardinality(station_ids) FROM official_city_week_stations WHERE municipality_code = '5107909'":                                            0,
		"SELECT station_count FROM official_city_week_sources":                                                                                            207,
		"SELECT count(*) FROM job_queue":                                                                                                                  0,
		"SELECT unknown_city_rows FROM official_city_week_sources":                                                                                        1,
		"SELECT (error_summary->'reasons'->>'conflicting-duplicate')::int FROM official_import_runs":                                                      1,
		"SELECT (error_summary->'reasons'->>'outside-window')::int FROM official_import_runs":                                                             1,
		"SELECT (error_summary->'unlisted'->>'ETHANOL')::int FROM official_import_runs":                                                                   205,
		"SELECT station_count FROM official_city_weeks WHERE municipality_code = '5103403' AND fuel_product = 'ETHANOL'":                                  6,
		"SELECT observation_count FROM official_city_weeks WHERE municipality_code = '5103403' AND fuel_product = 'ETHANOL'":                              7,
		"SELECT sum_milli_brl::int FROM official_city_weeks WHERE municipality_code = '5103403'":                                                          25200,
		"SELECT cardinality(station_ids) FROM official_city_week_stations WHERE municipality_code = '5103403'":                                            2,
		"SELECT count(*) FROM official_current_revisions WHERE survey_start = '2025-11-16' AND survey_end = '2025-11-22'":                                 1,
		"SELECT count(*) FROM official_station_prices WHERE amount_milli_brl = 3900 AND station_id = '" + first + "'":                                     1,
		"SELECT count(*) FROM official_station_prices WHERE amount_milli_brl = 4100 AND raw_price_text = '4,100' AND station_id = '" + second + "'::uuid": 1,
	} {
		if got := count(t, pool, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}

func TestHistoryFinishesAnInterruptedWeek(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	first := knownStation(t, pool, 1)
	knownStation(t, pool, 2)
	history := historyImport(pool)
	const url, sum = "https://example.test/revendas_lpc-4.xlsx", "sum-1"
	// The worker stopped after some rows were stored and before publication.
	begun, err := history.Import.BeginRun(ctx, odomain.ImportKey{SourceURL: url, SourceChecksum: sum, ParserVersion: ParserVersion}, pastWeek, pastWeek.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	var tally odomain.QuarantineTally
	if _, err := history.Import.StageBatch(ctx, begun.RevisionID, []odomain.PriceRow{{
		StationID: first, Product: "ETHANOL", Unit: "L", AmountMilli: 3900, RawText: "3,900", CollectedOn: pastWeek.AddDate(0, 0, 2), SourceRow: 11,
	}}, &tally); err != nil {
		t.Fatal(err)
	}
	if err := history.ImportWeek(ctx, url, sum, bytes.NewReader(weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)))); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_station_prices WHERE revision_id = $1", begun.RevisionID); n != 2 {
		t.Errorf("rows = %d, want 2", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_revisions WHERE status = 'published' AND id = $1", begun.RevisionID); n != 1 {
		t.Error("the interrupted revision was not the one published")
	}
}

func TestHistoryKeepsAPublishedWeek(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	knownStation(t, pool, 1)
	history := historyImport(pool)
	importer := history.Import
	// The week was published before the averages existed.
	begun, err := importer.BeginRun(ctx, odomain.ImportKey{SourceURL: "https://example.test/a.xlsx", SourceChecksum: "old", ParserVersion: ParserVersion}, pastWeek, pastWeek.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	var tally odomain.QuarantineTally
	price := odomain.PriceRow{StationID: knownStation(t, pool, 1), Product: "ETHANOL", Unit: "L", AmountMilli: 3333, RawText: "3,333", CollectedOn: pastWeek, SourceRow: 11}
	if _, err := importer.StageBatch(ctx, begun.RevisionID, []odomain.PriceRow{price}, &tally); err != nil {
		t.Fatal(err)
	}
	if fin, err := importer.FinishRun(ctx, begun.RunID, begun.RevisionID, &tally); err != nil || !fin.Published {
		t.Fatalf("finish = %+v, %v", fin, err)
	}
	workbook := weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek))
	for range 2 {
		if err := history.ImportWeek(ctx, "https://example.test/b.xlsx", "new", bytes.NewReader(workbook)); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM official_revisions"); n != 1 {
		t.Errorf("revisions = %d, want the published one only", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_station_prices WHERE amount_milli_brl = 3333"); n != 1 {
		t.Error("the published price changed")
	}
	if n := count(t, pool, "SELECT station_count FROM official_city_weeks WHERE revision_id = $1", begun.RevisionID); n != 6 {
		t.Errorf("city average of %d stations, want 6", n)
	}
}

func TestHistoryAndWeeklyImportMeetOnOneRevision(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	for seller := range 6 {
		knownStation(t, pool, seller+1)
	}
	start := pastWeek
	workbook := weekWorkbook(t, start, cuiabaWeek(start))
	name := "revendas_lpc_2025-11-16_2025-11-22"
	srv := fixtureServer(t, name, workbook)
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	weekly.Known = parentdirectory.NewRepository(pool).KnownCNPJs
	fileURL := srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx"
	raw, _ := json.Marshal(ImportPayload{Version: 1, SourceURL: fileURL, SurveyStart: "2025-11-16", SurveyEnd: "2025-11-22"})
	history := historyImport(pool)
	history.Fetch = weekly.Fetch
	past, _ := json.Marshal(HistoryImportPayload{Version: 1, SourceURL: fileURL})
	// The queue tries again, so a refused loser is fine; a second copy is not.
	for attempt := range 3 {
		var wait sync.WaitGroup
		failed := make([]error, 4)
		for i := range failed {
			wait.Go(func() {
				if i%2 == 0 {
					failed[i] = weekly.Handle(ctx, jobs.Job{Payload: raw})
				} else {
					failed[i] = history.Handle(ctx, jobs.Job{Payload: past})
				}
			})
		}
		wait.Wait()
		if err := errors.Join(failed...); err != nil && attempt == 2 {
			t.Fatalf("still failing: %v", err)
		}
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM official_current_revisions": 1, "SELECT count(*) FROM official_revisions WHERE status = 'published'": 1,
		"SELECT count(*) FROM official_station_prices": 6, "SELECT count(*) FROM official_city_weeks": 1,
	} {
		if got := count(t, pool, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}

// The newest row of a station names its newest week, so no import may store a row
// collected on a day of another week.
func TestWeeklyImportLeavesOutRowsOfAnotherWeek(t *testing.T) {
	pool := freshPool(t)
	rows := cuiabaWeek(pastWeek)
	for seller := range 200 {
		rows = append(rows, sheetRow{100 + seller, "SINOP", "MATO GROSSO", "4,000", pastWeek})
	}
	rows = append(rows, sheetRow{1, "CUIABÁ", "MATO GROSSO", "9,990", pastWeek.AddDate(1, 0, 0)}, sheetRow{2, "CUIABÁ", "MATO GROSSO", "9,990", pastWeek.AddDate(0, 0, -1)})
	name := "revendas_lpc_2025-11-16_2025-11-22"
	srv := fixtureServer(t, name, weekWorkbook(t, pastWeek, rows))
	raw, _ := json.Marshal(ImportPayload{Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx", SurveyStart: "2025-11-16", SurveyEnd: "2025-11-22"})
	if err := importHandler(t, pool, loopbackEntries(t, srv.URL)).Handle(t.Context(), jobs.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM official_current_revisions":                                        1,
		"SELECT count(*) FROM official_station_prices":                                           206,
		"SELECT count(*) FROM official_station_prices WHERE amount_milli_brl = 9990":             0,
		"SELECT (error_summary->'reasons'->>'outside-window')::int FROM official_import_runs":    2,
		"SELECT station_count FROM official_city_week_sources":                                   206,
		"SELECT max(station_count) FROM official_city_weeks WHERE municipality_code = '5103403'": 6,
	} {
		if got := count(t, pool, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}

func TestHistoryRefusesWhatIsNotAPastWeek(t *testing.T) {
	pool := freshPool(t)
	history := historyImport(pool)
	month := weekWorkbook(t, pastWeek.AddDate(0, 0, 1), cuiabaWeek(pastWeek))
	for name, workbook := range map[string][]byte{"Monday": month, "not a workbook": []byte("PK")} {
		if err := history.ImportWeek(t.Context(), "https://example.test/x.xlsx", name, bytes.NewReader(workbook)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// A sheet without one valid price waits for a person and publishes nothing.
	empty := weekWorkbook(t, pastWeek, []sheetRow{{1, "CUIABÁ", "MATO GROSSO", "-", pastWeek}})
	if err := history.ImportWeek(t.Context(), "https://example.test/y.xlsx", "empty", bytes.NewReader(empty)); err == nil || !strings.Contains(err.Error(), "refused: quarantine-share") {
		t.Errorf("the refusal was hidden: %v", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions"); n != 0 {
		t.Errorf("%d weeks published", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_city_weeks"); n != 0 {
		t.Errorf("%d averages of an unpublished week", n)
	}
}

// Discovery watches the present and the previous week. Published from here, they
// would lose the sellers that the directory does not know yet.
func TestHistoryLeavesTheNewestWeeksToTheWeeklyImport(t *testing.T) {
	pool := freshPool(t)
	history := historyImport(pool) // Its clock says Wednesday, 23 December 2026.
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	for _, start := range []time.Time{day(20), day(13)} {
		if err := history.ImportWeek(t.Context(), "https://example.test/new.xlsx", start.String(), bytes.NewReader(weekWorkbook(t, start, cuiabaWeek(start)))); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM official_import_runs"); n != 0 {
		t.Errorf("%d newest weeks imported", n)
	}
	knownStation(t, pool, 1)
	if err := history.ImportWeek(t.Context(), "https://example.test/old.xlsx", "old", bytes.NewReader(weekWorkbook(t, day(6), cuiabaWeek(day(6))))); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions WHERE survey_start = '2026-12-06'"); n != 1 {
		t.Error("the week before them was not imported")
	}
}

// weeklyImport runs the weekly import of one workbook, as discovery queues it.
func weeklyImport(t *testing.T, pool *pgxpool.Pool, start time.Time, rows []sheetRow, change func(*Import)) error {
	t.Helper()
	return weeklyWorkbook(t, pool, start, weekWorkbook(t, start, rows), change)
}

func weeklyWorkbook(t *testing.T, pool *pgxpool.Pool, start time.Time, workbook []byte, change func(*Import)) error {
	t.Helper()
	first, last := weekStrings(start)
	name := "revendas_lpc_" + first + "_" + last
	srv := fixtureServer(t, name, workbook)
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	weekly.Known = parentdirectory.NewRepository(pool).KnownCNPJs
	if change != nil {
		change(&weekly)
	}
	raw, _ := json.Marshal(ImportPayload{Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx", SurveyStart: first, SurveyEnd: last})
	return weekly.Handle(t.Context(), jobs.Job{Payload: raw})
}

func TestACorrectedSheetCorrectsTheCityOfAStation(t *testing.T) {
	pool := freshPool(t)
	rows := cuiabaWeek(pastWeek)
	if err := weeklyImport(t, pool, pastWeek, rows, nil); err != nil {
		t.Fatal(err)
	}
	rows[0].city = "SINOP"
	if err := weeklyImport(t, pool, pastWeek, rows, nil); err != nil {
		t.Fatal(err)
	}
	history := historyImport(pool)
	// An older week still places the station in its former city.
	older := pastWeek.AddDate(0, 0, -7)
	if err := history.ImportWeek(t.Context(), "https://example.test/older.xlsx", "older", bytes.NewReader(weekWorkbook(t, older, cuiabaWeek(older)))); err != nil {
		t.Fatal(err)
	}
	if _, err := history.Import.RefreshComparisons(t.Context()); err != nil {
		t.Fatal(err)
	}
	facts, err := officialread.NewReader(pool).Comparisons(t.Context(), []string{knownStation(t, pool, 1)})
	if err != nil || len(facts) != 1 {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	// Alone in Sinop now. In Cuiabá it was 300 below the 4200 of that week.
	if f := facts[0]; f.MunicipalityCode != "5107909" || f.CityStations != 1 || f.CityMean != nil || f.Weeks != [3]int{1, 1, 1} || *f.Deviation[2] != -300 {
		t.Errorf("comparison = %+v", f)
	}
}

// The first sheet of the newest week placed the station in Sinop by mistake. The
// second one puts it back in Cuiabá, or leaves it out.
// The first sheet of the newest week had the station, the corrected one does not.
// The week before it is then the newest one of the station.
func TestAPriceLeftOutByACorrectionShowsTheWeekBefore(t *testing.T) {
	pool := freshPool(t)
	station := knownStation(t, pool, 1)
	before, rows := cuiabaWeek(pastWeek.AddDate(0, 0, -7)), cuiabaWeek(pastWeek)
	before[0].price, rows[0].price = "3,500", "3,900"
	if err := weeklyImport(t, pool, pastWeek.AddDate(0, 0, -7), before, nil); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		sheet []sheetRow
		want  int64
	}{{rows, 3900}, {rows[1:], 3500}} {
		if err := weeklyImport(t, pool, pastWeek, step.sheet, nil); err != nil {
			t.Fatal(err)
		}
		groups, err := officialread.NewReader(pool).Groups(t.Context(), station, "")
		if err != nil || len(groups) != 1 || groups[0].Official == nil || groups[0].Official.AmountMilli != step.want {
			t.Errorf("groups = %+v, %v; want %d", groups, err, step.want)
		}
	}
}

func TestACorrectedSheetLeavesNothingOfTheFirstOne(t *testing.T) {
	for name, leftOut := range map[string]bool{"back": false, "left out": true} {
		t.Run(name, func(t *testing.T) {
			pool := freshPool(t)
			station := knownStation(t, pool, 1)
			history := historyImport(pool)
			before := pastWeek.AddDate(0, 0, -7)
			if err := history.ImportWeek(t.Context(), "https://example.test/before.xlsx", "before", bytes.NewReader(weekWorkbook(t, before, cuiabaWeek(before)))); err != nil {
				t.Fatal(err)
			}
			rows := cuiabaWeek(pastWeek)
			for seller := range 6 {
				rows = append(rows, sheetRow{20 + seller, "SINOP", "MATO GROSSO", "6,000", pastWeek})
			}
			wrong := append([]sheetRow{}, rows...)
			wrong[0].city = "SINOP"
			if leftOut {
				rows = rows[1:]
			}
			for _, sheet := range [][]sheetRow{wrong, rows} {
				if err := weeklyImport(t, pool, pastWeek, sheet, nil); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := history.Import.RefreshComparisons(t.Context()); err != nil {
				t.Fatal(err)
			}
			facts, err := officialread.NewReader(pool).Comparisons(t.Context(), []string{station})
			if err != nil || len(facts) != 1 {
				t.Fatalf("facts = %+v, %v", facts, err)
			}
			want := [3]int{2, 2, 2}
			if leftOut {
				want = [3]int{1, 1, 1}
			}
			if f := facts[0]; f.MunicipalityCode != "5103403" || f.Weeks != want || *f.Deviation[0] != -300 {
				t.Errorf("comparison = %+v %d", f, *f.Deviation[0])
			}
		})
	}
}

// ANP failed for some minutes and the second week arrives after the third. In
// the summer of 2025 the sheets lost a fifth of their rows within a month, so
// the third one would be refused beside the first.
func TestAMissingWeekNeverMakesTheNextOneLookBroken(t *testing.T) {
	pool := freshPool(t)
	for seller := range 5 {
		knownStation(t, pool, seller+1)
	}
	history := historyImport(pool)
	send := func(week, sellers int) error {
		start := pastWeek.AddDate(0, 0, 7*week)
		return history.ImportWeek(t.Context(), fmt.Sprintf("https://example.test/%d.xlsx", week), fmt.Sprint(week), bytes.NewReader(weekWorkbook(t, start, cuiabaWeek(start)[:sellers])))
	}
	for _, step := range []struct{ week, sellers int }{{0, 5}, {2, 3}, {1, 4}} {
		if err := send(step.week, step.sellers); err != nil {
			t.Fatalf("week %d: %v", step.week, err)
		}
	}
	// Beside the week right before it a loss is still a reason. A dead job keeps
	// the error of its last try, so every try has to name it.
	for try := range 3 {
		if err := send(3, 1); err == nil || !strings.Contains(err.Error(), "refused: row-drop") {
			t.Errorf("try %d hid the reason: %v", try+1, err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions"); n != 3 {
		t.Errorf("%d weeks published, want 3", n)
	}
}

// The averages of a public ranking count the sellers that are not in the
// directory, as the benchmark of the same week does.
func TestARankingOfAPastWeekAveragesTheWholeSheet(t *testing.T) {
	pool := freshPool(t)
	knownStation(t, pool, 1)
	rows := cuiabaWeek(pastWeek)
	for seller := range 3 {
		rows = append(rows, sheetRow{20 + seller, "SÃO PAULO", "SÃO PAULO", "4,000", pastWeek})
	}
	rows = append(rows, sheetRow{30, "ATLÂNTIDA", "MATO GROSSO", "5,000", pastWeek}) // Not a city.
	if err := historyImport(pool).ImportWeek(t.Context(), "https://example.test/week.xlsx", "sum", bytes.NewReader(weekWorkbook(t, pastWeek, rows))); err != nil {
		t.Fatal(err)
	}
	reader := officialread.NewReader(pool)
	revision, err := reader.ResolveRankingRevision(t.Context(), "2025-11-16")
	if err != nil {
		t.Fatal(err)
	}
	cuiaba := application.MunicipalityAggregate{State: "MT", MunicipalityCode: "5103403", SumMilliBrl: 25200, ObservationCount: 6, MinMilliBrl: 3900, MaxMilliBrl: 4500}
	saoPaulo := application.MunicipalityAggregate{State: "SP", MunicipalityCode: "3550308", SumMilliBrl: 12000, ObservationCount: 3, MinMilliBrl: 4000, MaxMilliBrl: 4000}
	for _, tc := range []struct {
		geography application.RankingGeography
		want      []application.MunicipalityAggregate
		sellers   int64
		rows      int64
	}{
		// The country also counts the seller whose city is not known.
		{application.RankingGeography{Level: "COUNTRY"}, []application.MunicipalityAggregate{cuiaba, saoPaulo}, 10, 9},
		{application.RankingGeography{Level: "STATE", UF: "SP"}, []application.MunicipalityAggregate{saoPaulo}, 3, 3},
		{application.RankingGeography{Level: "MUNICIPALITY", UF: "MT", IBGECode: "5103403"}, []application.MunicipalityAggregate{cuiaba}, 6, 6},
		{application.RankingGeography{Level: "MUNICIPALITY", UF: "SP", IBGECode: "5103403"}, nil, 0, 0},
	} {
		query := application.RankingQuery{Geography: tc.geography}
		query.Product.Fuel, query.Product.Unit = "ETHANOL", "L"
		query.Metric.Kind = "AREA_MEAN"
		got, err := reader.ReadRankingAt(t.Context(), query, revision)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Municipalities, tc.want) || got.SourceStations != tc.sellers || got.SourceObservations != tc.rows {
			t.Errorf("%+v: %+v", tc.geography, got)
		}
	}
}

func TestAStationThatMovedIsComparedWithTheCityOfEachWeek(t *testing.T) {
	pool := freshPool(t)
	moved := knownStation(t, pool, 1)
	history := historyImport(pool)
	// Three weeks in Cuiabá, 300 below 4200, then two in Sinop, 100 above 3800.
	// The newest arrives first, as in production.
	for _, week := range []int{4, 0, 3, 1, 2} {
		start := pastWeek.AddDate(0, 0, 7*week)
		rows := cuiabaWeek(start)
		for seller := range 5 {
			rows = append(rows, sheetRow{20 + seller, "SINOP", "MATO GROSSO", "3,780", start})
		}
		if week >= 3 {
			rows[0].city = "SINOP" // 3900 beside five of 3780: a mean of 3800.
		}
		if err := history.ImportWeek(t.Context(), fmt.Sprintf("https://example.test/%d.xlsx", week), fmt.Sprint(week), bytes.NewReader(weekWorkbook(t, start, rows))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := history.Import.RefreshComparisons(t.Context()); err != nil {
		t.Fatal(err)
	}
	facts, err := officialread.NewReader(pool).Comparisons(t.Context(), []string{moved})
	if err != nil || len(facts) != 1 {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	// Four weeks: 100, 100, -300, -300. Five weeks: one more of -300.
	f := facts[0]
	if f.MunicipalityCode != "5107909" || f.CityStations != 6 || *f.CityMean != 3800 || f.Weeks != [3]int{4, 5, 5} || *f.Deviation[0] != -100 || *f.Deviation[2] != -140 {
		t.Errorf("comparison = %+v %v %v", f, *f.Deviation[0], *f.Deviation[2])
	}
}

// The averages of a week belong to the sheet that is current when they are stored.
func TestAveragesNeverJoinAReplacedSheet(t *testing.T) {
	pool := freshPool(t)
	rows := cuiabaWeek(pastWeek)
	if err := weeklyImport(t, pool, pastWeek, rows, nil); err != nil {
		t.Fatal(err)
	}
	var first string
	if err := pool.QueryRow(t.Context(), "SELECT revision_id::text FROM official_current_revisions").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM official_city_weeks; DELETE FROM official_city_week_stations; DELETE FROM official_city_week_sources"); err != nil {
		t.Fatal(err)
	}
	rows[0].price = "3,800"
	if err := weeklyImport(t, pool, pastWeek, rows, nil); err != nil {
		t.Fatal(err)
	}
	stored, err := officialadapters.NewImporter(pool).AttachCities(t.Context(), first, officialadapters.CitySnapshot{SourceChecksum: "x", Stations: map[string]string{knownStation(t, pool, 1): "1100122"}})
	if err != nil || stored {
		t.Fatalf("stored = %v, %v", stored, err)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_city_week_stations WHERE municipality_code = '1100122'"); n != 0 {
		t.Error("a replaced sheet moved a station")
	}
}

func TestARetryAsksForTheComparisonAgain(t *testing.T) {
	pool := freshPool(t)
	var asked []string
	broken := true
	change := func(weekly *Import) {
		weekly.Compare = func(_ context.Context, revisionID string) error {
			if broken {
				return errors.New("the worker stopped here")
			}
			asked = append(asked, revisionID)
			return nil
		}
	}
	first, last := weekStrings(pastWeek)
	name := "revendas_lpc_" + first + "_" + last
	srv := fixtureServer(t, name, weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)))
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	change(&weekly)
	raw, _ := json.Marshal(ImportPayload{Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx", SurveyStart: first, SurveyEnd: last})
	if err := weekly.Handle(t.Context(), jobs.Job{Payload: raw}); err == nil {
		t.Fatal("the failure was hidden")
	}
	broken = false
	if err := weekly.Handle(t.Context(), jobs.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	var current string
	if err := pool.QueryRow(t.Context(), "SELECT revision_id::text FROM official_current_revisions").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != current {
		t.Errorf("asked for %v, want %s", asked, current)
	}
}

func TestComparisonFollowsThePublishedWeeks(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	first, second := knownStation(t, pool, 1), knownStation(t, pool, 2)
	alone := knownStation(t, pool, 9)
	knownStation(t, pool, 8)
	history := historyImport(pool)
	const weeks = 53 // The newest week and the same one a year before.
	newest := pastWeek.AddDate(0, 0, 7*(weeks-1))
	var wait sync.WaitGroup
	failed := make([]error, weeks)
	for i := range weeks {
		start := newest.AddDate(0, 0, -7*i)
		rows := cuiabaWeek(start) // The mean is 4200: seller 1 stands 300 below, seller 2 100 below.
		if i == 2 {
			rows = rows[1:]                                                          // Seller 1 was not visited in this week.
			rows = append(rows, sheetRow{8, "SINOP", "MATO GROSSO", "4,000", start}) // As many rows as the other weeks.
		}
		if i == weeks-1 {
			for j := range rows {
				rows[j].price = "4,000"
			}
		}
		rows = append(rows, sheetRow{9, "BARRA DO BUGRES", "MATO GROSSO", "4,800", start}) // Alone in its city.
		workbook := weekWorkbook(t, start, rows)
		wait.Go(func() {
			failed[i] = history.ImportWeek(ctx, fmt.Sprintf("https://example.test/%d.xlsx", i), fmt.Sprint("sum-", i), bytes.NewReader(workbook))
		})
		if i%4 == 3 {
			wait.Wait()
		}
	}
	wait.Wait()
	if err := errors.Join(failed...); err != nil {
		t.Fatal(err)
	}
	for range 2 { // Building it again gives the same rows.
		if done, err := history.Import.RefreshComparisons(ctx); err != nil || done.Stored != 4 || done.Removed != 0 {
			t.Fatalf("refresh = %+v, %v", done, err)
		}
	}
	facts, err := officialread.NewReader(pool).Comparisons(ctx, []string{first, second, alone})
	if err != nil || len(facts) != 3 {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	for _, fact := range facts {
		switch fact.StationID {
		case first:
			// The week without seller 1 has another mean and must not count.
			if fact.Weeks != [3]int{3, 11, 51} || *fact.Deviation[0] != -300 || *fact.Deviation[1] != -300 || *fact.Deviation[2] != -300 {
				t.Errorf("first = %+v %d %d %d", fact, *fact.Deviation[0], *fact.Deviation[1], *fact.Deviation[2])
			}
			if fact.LastAmountMilli != 3900 || fact.CityStations != 6 || *fact.CityMean != 4200 || *fact.EarlierMean[0] != 4200 || *fact.EarlierMean[2] != 4000 {
				t.Errorf("city of the first = %+v", fact)
			}
		case second:
			// Three weeks at -100 and one, without seller 1, at -160.
			if fact.Weeks != [3]int{4, 12, 52} || *fact.Deviation[0] != -115 {
				t.Errorf("second = %+v %d", fact, *fact.Deviation[0])
			}
		case alone:
			if fact.Weeks != [3]int{} || fact.Deviation[0] != nil || fact.CityMean != nil || fact.CityStations != 1 || fact.LastAmountMilli != 4800 {
				t.Errorf("alone = %+v", fact)
			}
		}
	}
}

func TestPlanQueuesTheOldestWeekFirst(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	var page strings.Builder
	for week := range 6 {
		fmt.Fprintf(&page, `<a href="arquivos-lpc/revendas_lpc-%d.xlsx">x</a>`, week)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(page.String())) }))
	t.Cleanup(srv.Close)
	allow := loopbackEntries(t, srv.URL)
	allow[0].Kind = source.KindStationDetail
	listing := allow[0]
	listing.Kind, listing.PathPrefix, listing.FileGlob = source.KindListing, "/semanas", "semanas"
	fetcher := source.NewFetcher(append(allow, listing))
	fetcher.InsecureTLS, fetcher.IPAllow = true, func(netip.Addr) bool { return true }
	plan := HistoryPlan{Fetch: &fetcher, ListingURL: srv.URL + "/semanas", DB: pool,
		Now: func() time.Time { return time.Date(2026, 12, 23, 6, 13, 30, 0, time.UTC) }}
	ask := func(weeks int) error {
		payload, _ := json.Marshal(HistoryPlanPayload{Version: 1, Weeks: weeks})
		return plan.Handle(ctx, jobs.Job{Payload: payload})
	}
	for range 2 {
		if err := ask(4); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT kind, coalesce(payload->>'source_url', ''), not_before FROM job_queue ORDER BY not_before`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var kind, url string
		var at time.Time
		if err := rows.Scan(&kind, &url, &at); err != nil {
			t.Fatal(err)
		}
		got = append(got, kind+" "+url[strings.LastIndex(url, "/")+1:]+" "+at.UTC().Format("15:04:05"))
	}
	want := []string{
		"anp-history-import revendas_lpc-3.xlsx 06:13:30",
		"anp-history-import revendas_lpc-2.xlsx 06:14:30",
		"anp-history-import revendas_lpc-1.xlsx 08:15:00", // After the backup and the registry sync.
		"anp-history-import revendas_lpc-0.xlsx 08:16:00",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("queue:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A larger plan of the same day adds what is missing, and a week that ended
	// dead gets another life.
	if _, err := pool.Exec(ctx, "UPDATE job_queue SET status = CASE WHEN payload->>'source_url' LIKE '%-3.xlsx' THEN 'dead' ELSE 'done' END"); err != nil {
		t.Fatal(err)
	}
	if err := ask(6); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM job_queue WHERE status = 'queued'"); n != 3 {
		t.Errorf("%d weeks queued by the larger plan, want 5, 4 and again 3", n)
	}
	for _, weeks := range []int{0, 7, MaxHistoryWeeks + 1} {
		if err := ask(weeks); err == nil {
			t.Errorf("%d weeks accepted from a page of six", weeks)
		}
	}
}

// All weeks of an hour share one refresh at the next full hour. A week that ends
// later, or in another plan, brings the next one.
func TestEveryPastWeekReachesTheComparison(t *testing.T) {
	pool := freshPool(t)
	knownStation(t, pool, 1)
	name := "revendas_lpc_2025-11-16_2025-11-22"
	srv := fixtureServer(t, name, weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)))
	history := historyImport(pool)
	history.Fetch = importHandler(t, pool, loopbackEntries(t, srv.URL)).Fetch
	payload, _ := json.Marshal(HistoryImportPayload{Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx"})
	at := func(clock string) error {
		moment, err := time.Parse("2006-01-02 15:04", "2026-12-23 "+clock)
		if err != nil {
			t.Fatal(err)
		}
		history.Now = func() time.Time { return moment }
		return history.Handle(t.Context(), jobs.Job{Payload: payload})
	}
	for _, clock := range []string{"04:10", "04:59", "05:00", "06:14"} {
		if err := at(clock); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(t.Context(), "SELECT to_char(not_before AT TIME ZONE 'UTC', 'HH24:MI') FROM job_queue WHERE kind = $1 ORDER BY not_before", ComparisonRefreshKind)
	if err != nil {
		t.Fatal(err)
	}
	starts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || strings.Join(starts, " ") != "05:00 06:00 08:15" {
		t.Errorf("refreshes at %v, %v", starts, err)
	}
	// A new attempt inside the quiet hours waits for their end.
	if wait, ok := jobs.Postponed(at("07:00")); !ok || wait != 75*time.Minute {
		t.Errorf("wait = %s, %v", wait, ok)
	}
}
