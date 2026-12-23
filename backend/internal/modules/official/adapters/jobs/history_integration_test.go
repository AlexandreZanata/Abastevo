//go:build integration

package jobs

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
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
		cells(10, "CNPJ", "MUNICÍPIO", "ESTADO", "PRODUTO", "PREÇO DE REVENDA", "DATA DA COLETA")
	for i, row := range rows {
		serial := int(row.day.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)
		at := i + 11
		line := cells(at, sellerCNPJ(row.seller), row.city, row.state, "ETANOL", row.price)
		sheet += strings.TrimSuffix(line, `</row>`) + fmt.Sprintf(`<c r="F%d"><v>%d</v></c></row>`, at, serial)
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
		Parser: anp.Parser{Limits: anp.DefaultLimits()},
		Import: officialadapters.NewImporter(pool),
		Known:  parentdirectory.NewRepository(pool).KnownCNPJs,
		Now:    func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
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
		"SELECT count(*) FROM job_queue":                                                                                                                  0,
		"SELECT unknown_city_rows FROM official_city_week_sources":                                                                                        1,
		"SELECT (error_summary->'reasons'->>'conflicting-duplicate')::int FROM official_import_runs":                                                      1,
		"SELECT (error_summary->'reasons'->>'outside-window')::int FROM official_import_runs":                                                             1,
		"SELECT (error_summary->'unlisted'->>'ETHANOL')::int FROM official_import_runs":                                                                   205,
		"SELECT station_count FROM official_city_weeks WHERE municipality_code = '5103403' AND fuel_product = 'ETHANOL'":                                  6,
		"SELECT sum_milli_brl::int FROM official_city_weeks WHERE municipality_code = '5103403'":                                                          25200,
		"SELECT count(*) FROM official_station_cities WHERE municipality_code = '5103403'":                                                                2,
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
	open := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	month := weekWorkbook(t, pastWeek.AddDate(0, 0, 1), cuiabaWeek(pastWeek))
	for name, workbook := range map[string][]byte{"open week": weekWorkbook(t, open, cuiabaWeek(open)), "Monday": month, "not a workbook": []byte("PK")} {
		if err := history.ImportWeek(t.Context(), "https://example.test/x.xlsx", name, bytes.NewReader(workbook)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// A sheet without one valid price waits for a person and publishes nothing.
	empty := weekWorkbook(t, pastWeek, []sheetRow{{1, "CUIABÁ", "MATO GROSSO", "-", pastWeek}})
	if err := history.ImportWeek(t.Context(), "https://example.test/y.xlsx", "empty", bytes.NewReader(empty)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions"); n != 0 {
		t.Errorf("%d weeks published", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_city_weeks"); n != 0 {
		t.Errorf("%d averages of an unpublished week", n)
	}
}

func TestComparisonFollowsThePublishedWeeks(t *testing.T) {
	pool := freshPool(t)
	ctx := t.Context()
	first, second := knownStation(t, pool, 1), knownStation(t, pool, 2)
	alone := knownStation(t, pool, 9)
	history := historyImport(pool)
	const weeks = 53 // The newest week and the same one a year before.
	newest := pastWeek.AddDate(0, 0, 7*(weeks-1))
	var wait sync.WaitGroup
	failed := make([]error, weeks)
	for i := range weeks {
		start := newest.AddDate(0, 0, -7*i)
		rows := cuiabaWeek(start) // The mean is 4200: seller 1 stands 300 below, seller 2 100 below.
		if i == 2 {
			rows = rows[1:] // Seller 1 was not visited in this week.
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
		if done, err := history.Import.RefreshComparisons(ctx); err != nil || done.Stored != 3 || done.Removed != 0 {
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
			if fact.Weeks != [3]int{} || fact.Deviation[0] != nil || fact.CityMean != nil || fact.LastAmountMilli != 4800 {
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
		"official-comparison-refresh  08:22:00",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("queue:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, weeks := range []int{0, 7, MaxHistoryWeeks + 1} {
		if err := ask(weeks); err == nil {
			t.Errorf("%d weeks accepted from a page of six", weeks)
		}
	}
}
