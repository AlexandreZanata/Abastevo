//go:build integration

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// gasRow is one cooking-gas seller of an invented sheet with the column titles
// that ANP uses.
type gasRow struct {
	seller             int
	legal, trade, city string
}

func gasWorkbook(t *testing.T, start time.Time, rows []gasRow) []byte {
	t.Helper()
	sheet := sheetLine(6, "PERÍODO: "+start.Format("02/01/2006")+" A "+start.AddDate(0, 0, 6).Format("02/01/2006")) +
		sheetLine(10, "CNPJ", "RAZÃO", "FANTASIA", "MUNICÍPIO", "ESTADO", "PRODUTO", "UNIDADE DE MEDIDA", "PREÇO DE REVENDA", "DATA DA COLETA")
	for i, row := range rows {
		sheet += sheetLine(11+i, sellerCNPJ(row.seller), row.legal, row.trade, row.city, "MATO GROSSO", "GLP", "R$ / 13 kg",
			fmt.Sprintf("1%02d.5", row.seller), start.AddDate(0, 0, 2).Format("2006-01-02"))
	}
	return replaceSheet(t, fixtureWorkbook(t), `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheet+`</sheetData></worksheet>`)
}

func sheetLine(number int, values ...string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<row r="%d">`, number)
	for i, value := range values {
		fmt.Fprintf(&out, `<c r="%c%d" t="str"><v>%s</v></c>`, 'A'+i, number, value)
	}
	return out.String() + `</row>`
}

// gasRanking answers "name, name" for the gas sellers of a city, cheapest first,
// each one as the directory shows it.
func gasRanking(t *testing.T, pool *pgxpool.Pool, start time.Time, uf, city string) string {
	t.Helper()
	reader := officialread.NewReader(pool)
	query := application.RankingQuery{Limit: 20, Geography: application.RankingGeography{Level: "MUNICIPALITY", UF: uf, IBGECode: city}}
	query.Product.Fuel, query.Product.Unit = "LPG_P13", "KG_13"
	query.Metric.Kind, query.Metric.Sort = "OBSERVATION_PRICE", "ASC"
	revision, err := reader.ResolveRankingRevision(t.Context(), start.Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	found, err := reader.ReadRankingAt(t.Context(), query, revision)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, row := range found.Stations {
		station, err := parentdirectory.NewRepository(pool).Station(t.Context(), row.StationID)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, station.DisplayName)
	}
	return strings.Join(names, ", ")
}

const cuiaba, sinop = "5103403", "5107909"

func TestAWeeklySheetNamesAndPlacesItsGasSellers(t *testing.T) {
	pool := freshPool(t)
	rows := []gasRow{
		{1, "GAS UM COMERCIO LTDA", "GAS DO CENTRO", "CUIABÁ"},
		{2, "GAS DOIS COMERCIO LTDA", "", "CUIABÁ"},
		{3, "PESSOA INVENTADA 12345678909", "", "CUIABÁ"},
		{4, "PESSOA INVENTADA 123456789-09", ".", "CUIABÁ"},
		{5, "PESSOA INVENTADA 1234567890", "", "CUIABÁ"},
		{6, "12345678909", "", "CUIABÁ"},
		{7, "GAS SETE LTDA", "GAS DO NORTE", "SINOP"},
		{8, "GAS OITO LTDA", "", "ATLÂNTIDA"}, // Not a city.
	}
	if err := weeklyWorkbook(t, pool, pastWeek, gasWorkbook(t, pastWeek, rows), nil); err != nil {
		t.Fatal(err)
	}
	want := "GAS DO CENTRO, GAS DOIS COMERCIO LTDA, PESSOA INVENTADA, PESSOA INVENTADA, PESSOA INVENTADA, Posto " + sellerCNPJ(6)
	if got := gasRanking(t, pool, pastWeek, "MT", cuiaba); got != want {
		t.Errorf("Cuiabá = %q, want %q", got, want)
	}
	if got := gasRanking(t, pool, pastWeek, "MT", sinop); got != "GAS DO NORTE" {
		t.Errorf("Sinop = %q", got)
	}
	if n := count(t, pool, "SELECT count(*) FROM directory_stations WHERE display_name = 'GAS OITO LTDA' AND municipality_code IS NULL AND state IS NULL"); n != 1 {
		t.Error("a city that does not exist was guessed, or its seller lost the name")
	}
	if n := count(t, pool, "SELECT count(*) FROM directory_stations WHERE public_search_name ~ '[0-9]{9}' AND display_name !~ '^Posto '"); n != 0 {
		t.Errorf("%d stored names keep a CPF", n)
	}
}

// withoutNames is the weekly import as it was: it stored "Posto <CNPJ>" and no city.
func withoutNames(weekly *Import) { weekly.Describe = nil }

// readAgain reads the sheet of a week that is already published, as the plan of
// the price history does.
func readAgain(t *testing.T, pool *pgxpool.Pool, workbook []byte) {
	t.Helper()
	sum := fmt.Sprintf("sha256:%x", sha256.Sum256(workbook))
	if err := historyImport(pool).ImportWeek(t.Context(), "https://example.test/again.xlsx", sum, bytes.NewReader(workbook)); err != nil {
		t.Fatal(err)
	}
}

func TestReadingASheetAgainRepairsTheSellersOfTheOldImport(t *testing.T) {
	pool := freshPool(t)
	workbook := gasWorkbook(t, pastWeek, []gasRow{{1, "GAS UM LTDA", "GAS DO CENTRO", "CUIABÁ"}, {2, "GAS DOIS LTDA", "", "CUIABÁ"}})
	if err := weeklyWorkbook(t, pool, pastWeek, workbook, withoutNames); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM directory_stations WHERE display_name LIKE 'Posto 1%' AND municipality_code IS NULL"); n != 2 {
		t.Fatalf("%d sellers without a name, want the two of the old import", n)
	}
	facts := "SELECT md5(string_agg(p::text, ',' ORDER BY p.id))::text FROM official_station_prices p"
	before := text(t, pool, facts)
	readAgain(t, pool, workbook)
	if got := gasRanking(t, pool, pastWeek, "MT", cuiaba); got != "GAS DO CENTRO, GAS DOIS LTDA" {
		t.Errorf("Cuiabá = %q", got)
	}
	if text(t, pool, facts) != before || count(t, pool, "SELECT count(*) FROM official_revisions") != 1 {
		t.Error("the repair changed a published price")
	}
	// Once more, and nothing is written.
	versions := "SELECT string_agg(xmin::text, ',' ORDER BY id) FROM directory_stations"
	written := text(t, pool, versions)
	readAgain(t, pool, workbook)
	if text(t, pool, versions) != written {
		t.Error("the same sheet wrote the sellers twice")
	}
}

func TestTheNewestSurveyDescribesASeller(t *testing.T) {
	pool := freshPool(t)
	next := pastWeek.AddDate(0, 0, 7)
	first := gasWorkbook(t, pastWeek, []gasRow{{1, "PESSOA INVENTADA 12345678909", "", "CUIABÁ"}, {2, "GAS DOIS LTDA", "", "CUIABÁ"}, {3, "GAS TRES LTDA", "", "CUIABÁ"}})
	second := gasWorkbook(t, next, []gasRow{{1, "GAS INVENTADO LTDA", "", "SINOP"}, {3, "12345678909", "", "ATLÂNTIDA"}, {4, "GAS QUATRO LTDA", "", "SINOP"}})
	for start, workbook := range map[time.Time][]byte{pastWeek: first, next: second} {
		if err := weeklyWorkbook(t, pool, start, workbook, withoutNames); err != nil {
			t.Fatal(err)
		}
	}
	// The newest first, as a retry may bring them, and then the older one.
	readAgain(t, pool, second)
	readAgain(t, pool, first)
	if got := gasRanking(t, pool, next, "MT", sinop); got != "GAS INVENTADO LTDA, GAS QUATRO LTDA" {
		t.Errorf("an older sheet won: Sinop = %q", got)
	}
	// It still gives what the newest one did not say.
	if got := gasRanking(t, pool, pastWeek, "MT", cuiaba); got != "GAS DOIS LTDA, GAS TRES LTDA" {
		t.Errorf("Cuiabá = %q", got)
	}
	// A corrected sheet of the same week corrects, and the one it replaced is history.
	corrected := gasWorkbook(t, next, []gasRow{{1, "GAS CORRIGIDO LTDA", "", "CUIABÁ"}, {3, "GAS TRES LTDA", "GAS TRES", "SINOP"}, {4, "GAS QUATRO LTDA", "", "SINOP"}})
	if err := weeklyWorkbook(t, pool, next, corrected, nil); err != nil {
		t.Fatal(err)
	}
	readAgain(t, pool, second)
	if got := gasRanking(t, pool, next, "MT", cuiaba) + " / " + gasRanking(t, pool, next, "MT", sinop); got != "GAS CORRIGIDO LTDA / GAS TRES, GAS QUATRO LTDA" {
		t.Errorf("after the correction: %q", got)
	}
}

func TestARetryDescribesTheSellersOfAPublishedSheet(t *testing.T) {
	pool := freshPool(t)
	first, last := weekStrings(pastWeek)
	name := "revendas_lpc_" + first + "_" + last
	srv := fixtureServer(t, name, gasWorkbook(t, pastWeek, []gasRow{{1, "GAS UM LTDA", "", "CUIABÁ"}}))
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	describe := weekly.Describe
	weekly.Describe = func(context.Context, time.Time, []Seller) error { return errors.New("the worker stopped here") }
	raw, _ := json.Marshal(ImportPayload{Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/" + name + ".xlsx", SurveyStart: first, SurveyEnd: last})
	if err := weekly.Handle(t.Context(), jobs.Job{Payload: raw}); err == nil {
		t.Fatal("the failure was hidden")
	}
	weekly.Describe = describe
	if err := weekly.Handle(t.Context(), jobs.Job{Payload: raw}); err != nil {
		t.Fatal(err)
	}
	if got := gasRanking(t, pool, pastWeek, "MT", cuiaba); got != "GAS UM LTDA" {
		t.Errorf("Cuiabá = %q", got)
	}
}

func TestASheetThatWaitsForReviewDescribesNobody(t *testing.T) {
	pool := freshPool(t)
	broken := gasWorkbook(t, pastWeek, []gasRow{{1, "GAS UM LTDA", "", "CUIABÁ"}, {2, "GAS DOIS LTDA", "", "CUIABÁ"}})
	broken = replaceSheet(t, broken, strings.Replace(sheetOf(t, broken), "102.5", "-", 1)) // Half of the rows are refused.
	for range 2 {
		if err := weeklyWorkbook(t, pool, pastWeek, broken, nil); err == nil || !strings.Contains(err.Error(), "refused: quarantine-share") {
			t.Fatalf("the refusal was hidden: %v", err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions"); n != 0 {
		t.Fatal("the broken sheet was published")
	}
	if n := count(t, pool, "SELECT count(*) FROM directory_stations WHERE municipality_code IS NOT NULL OR display_name NOT LIKE 'Posto 1%'"); n != 0 {
		t.Errorf("%d sellers described by a sheet in review", n)
	}
}

func text(t *testing.T, pool *pgxpool.Pool, query string) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(t.Context(), query).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func sheetOf(t *testing.T, workbook []byte) string {
	t.Helper()
	in, err := zip.NewReader(bytes.NewReader(workbook), int64(len(workbook)))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := fs.ReadFile(in, "xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	return string(sheet)
}
