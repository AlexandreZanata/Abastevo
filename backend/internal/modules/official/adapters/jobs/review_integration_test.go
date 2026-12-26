//go:build integration

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// nationalRow is one line of an invented sheet that covers several states.
type nationalRow struct {
	seller                                    int
	city, state, postal, product, unit, price string
}

// citiesOf lists the first cities of a state by their code.
func citiesOf(t *testing.T, state string, n int) []string {
	t.Helper()
	var table map[string]municipalities.Entry
	if err := json.Unmarshal(municipalities.Raw(), &table); err != nil {
		t.Fatal(err)
	}
	var codes []string
	for code, city := range table {
		if city.UF == state && !strings.Contains(city.Name, "'") {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	names := make([]string, 0, n)
	for _, code := range codes[:n] {
		names = append(names, table[code].Name)
	}
	return names
}

// nationalWeek has 240 sellers in 60 cities. Every one sells ethanol and gasoline,
// half of them natural gas. Sergipe and Tocantins, the last states, have 15% of
// the rows.
func nationalWeek(t *testing.T) []nationalRow {
	t.Helper()
	type place struct{ city, state string }
	places := func(names map[string]string, n int) []place {
		var out []place
		for _, letters := range slices.Sorted(func(yield func(string) bool) {
			for state := range names {
				if !yield(state) {
					return
				}
			}
		}) {
			for _, city := range citiesOf(t, letters, n) {
				out = append(out, place{city, names[letters]})
			}
		}
		return out
	}
	large, small := places(map[string]string{"MT": "MATO GROSSO", "SP": "SAO PAULO"}, 26), places(map[string]string{"SE": "SERGIPE", "TO": "TOCANTINS"}, 4)
	var rows []nationalRow
	for i := range 240 {
		at := large[i%len(large)]
		if i >= 204 {
			at = small[i%len(small)]
		}
		add := func(product, unit string, price int) {
			price += 10 * (i % 10)
			rows = append(rows, nationalRow{i + 1, at.city, at.state, "78000000", product, unit, fmt.Sprintf("%d,%03d", price/1000, price%1000)})
		}
		add("ETANOL", "R$ / litro", 4000)
		add("GASOLINA COMUM", "R$ / litro", 6000)
		if i%2 == 0 {
			add("GNV", "R$ / m³", 4500)
		}
	}
	return rows
}

// wideWeek has 1005 sellers, so that natural gas, with 100 prices, and Amapá, with
// 10, are as small a part of the week as they are in the real sheets.
func wideWeek(t *testing.T) []nationalRow {
	t.Helper()
	cities := append(citiesOf(t, "SP", 60), citiesOf(t, "AP", 1)...)
	var rows []nationalRow
	for i := range 1005 {
		city, state := cities[i%60], "SAO PAULO"
		if i >= 1000 {
			city, state = cities[60], "AMAPA"
		}
		rows = append(rows, nationalRow{i + 1, city, state, "78000000", "ETANOL", "R$ / litro", "4,000"},
			nationalRow{i + 1, city, state, "78000000", "GASOLINA COMUM", "R$ / litro", "6,000"})
		if i < 100 {
			rows = append(rows, nationalRow{i + 1, city, state, "78000000", "GNV", "R$ / m³", "4,500"})
		}
	}
	return rows
}

func nationalWorkbook(t *testing.T, start time.Time, rows []nationalRow) []byte {
	t.Helper()
	var sheet strings.Builder
	sheet.WriteString(sheetLine(6, "PERÍODO: "+start.Format("02/01/2006")+" A "+start.AddDate(0, 0, 6).Format("02/01/2006")))
	sheet.WriteString(sheetLine(10, "CNPJ", "CEP", "MUNICÍPIO", "ESTADO", "PRODUTO", "UNIDADE DE MEDIDA", "PREÇO DE REVENDA", "DATA DA COLETA"))
	day := start.AddDate(0, 0, 2).Format(time.DateOnly)
	for i, row := range rows {
		sheet.WriteString(sheetLine(11+i, sellerCNPJ(row.seller), row.postal, row.city, row.state, row.product, row.unit, row.price, day))
	}
	return replaceSheet(t, fixtureWorkbook(t), `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheet.String()+`</sheetData></worksheet>`)
}

// changePrices multiplies the price of a product, or of all of them.
func changePrices(rows []nationalRow, product string, factor float64) {
	for i := range rows {
		if product != "" && rows[i].product != product {
			continue
		}
		var whole, part int
		_, _ = fmt.Sscanf(rows[i].price, "%d,%d", &whole, &part)
		milli := int(float64(1000*whole+part)*factor + 0.5)
		rows[i].price = fmt.Sprintf("%d,%03d", milli/1000, milli%1000)
	}
}

func without(rows []nationalRow, leave func(i int, row nationalRow) bool) []nationalRow {
	var out []nationalRow
	for i, row := range rows {
		if !leave(i, row) {
			out = append(out, row)
		}
	}
	return out
}

// newFuel gives every eighth seller a price of a fuel that is in no list.
func newFuel(rows []nationalRow) []nationalRow {
	for _, row := range rows[:len(rows):len(rows)] {
		if row.product == "ETANOL" && row.seller%8 == 0 {
			row.product, row.price = "FUEL X", "5,000"
			rows = append(rows, row)
		}
	}
	return rows
}

func heldCodes(err error) []string {
	var codes []string
	for code := range odomain.Holds() {
		if err != nil && strings.Contains(err.Error(), odomain.ExplainHold(code)) {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	return codes
}

// A file with a perfect form may still say something that cannot be true, or that
// somebody has to look at (B-BR-SOURCE-10).
func TestTheContentOfAWeekIsComparedWithTheWeekBefore(t *testing.T) {
	pool := freshPool(t)
	before := pastWeek.AddDate(0, 0, -7)
	if err := weeklyWorkbook(t, pool, before, nationalWorkbook(t, before, nationalWeek(t)), nil); err != nil {
		t.Fatal(err)
	}
	const answers = "SELECT revision_id::text || survey_start::text FROM official_current_revisions"
	published := text(t, pool, answers)
	for name, tc := range map[string]struct {
		change func([]nationalRow) []nationalRow
		want   []string
		detail string
	}{
		"one fuel 26% up": {func(rows []nationalRow) []nationalRow {
			changePrices(rows, "ETANOL", 1.26)
			return rows
		}, []string{odomain.HoldPriceJump}, "(ETHANOL: +26%)"},
		"one fuel 30% down": {func(rows []nationalRow) []nationalRow {
			changePrices(rows, "GASOLINA COMUM", 0.7)
			return rows
		}, []string{odomain.HoldPriceJump}, "(GASOLINE_REGULAR: -30%)"},
		"prices in cents": {func(rows []nationalRow) []nationalRow {
			changePrices(rows, "", 100)
			return rows
		}, []string{odomain.HoldEmpty, odomain.HoldPriceRange}, "(600 of 600 rows)"},
		"no natural gas": {func(rows []nationalRow) []nationalRow {
			return without(rows, func(_ int, row nationalRow) bool { return row.product == "GNV" })
		}, []string{odomain.HoldProductGone}, "(CNG: 0 rows, 120 before)"},
		"cut after SAO PAULO": {func(rows []nationalRow) []nationalRow {
			return without(rows, func(_ int, row nationalRow) bool { return row.state > "SAO PAULO" })
		}, []string{odomain.HoldStatesMissing}, "(SE, TO)"},
		"a third of the cities fewer": {func(rows []nationalRow) []nationalRow {
			cities := citiesOf(t, "SP", 26)
			for i, row := range rows {
				if at := slices.Index(cities, row.city); row.state == "SAO PAULO" && at >= 6 {
					rows[i].city = cities[at%6]
				}
			}
			return rows
		}, []string{odomain.HoldCitiesDrop}, "(40 cities, 60 before)"},
		"5% of the cities renamed": {func(rows []nationalRow) []nationalRow {
			for i := 0; i < len(rows); i += 20 {
				rows[i].city = "NOVA " + rows[i].city + " DO TESTE"
			}
			return rows
		}, []string{odomain.HoldCitiesUnknown}, "(30 of 600 rows)"},
		"state and city changed places": {func(rows []nationalRow) []nationalRow {
			for i := range rows {
				rows[i].city, rows[i].state = rows[i].state, rows[i].city
			}
			return rows
		}, []string{odomain.HoldCitiesDrop, odomain.HoldCitiesUnknown, odomain.HoldStatesMissing}, "(600 of 600 rows)"},
		"price and postal code changed places": {func(rows []nationalRow) []nationalRow {
			for i := range rows {
				rows[i].price, rows[i].postal = rows[i].postal, rows[i].price
			}
			return rows
		}, []string{odomain.HoldEmpty, odomain.HoldPriceRange}, "(600 of 600 rows)"},
		"new fuel, and ethanol 70% smaller": {func(rows []nationalRow) []nationalRow {
			return newFuel(without(rows, func(i int, row nationalRow) bool { return row.product == "ETANOL" && row.seller%10 >= 3 }))
		}, []string{odomain.HoldProductGone, odomain.HoldQuarantineShare, odomain.HoldRowDrop}, "(ETHANOL: 72 rows, 240 before)"},
	} {
		t.Run(name, func(t *testing.T) {
			err := weeklyWorkbook(t, pool, pastWeek, nationalWorkbook(t, pastWeek, tc.change(nationalWeek(t))), nil)
			if got := heldCodes(err); !slices.Equal(got, tc.want) {
				t.Errorf("held with %v, want %v: %v", got, tc.want, err)
			} else if !strings.Contains(err.Error(), tc.detail) {
				t.Errorf("%q does not tell %q", err, tc.detail)
			}
			if got := text(t, pool, answers); got != published {
				t.Errorf("published weeks = %s, want %s", got, published)
			}
		})
	}
}

func TestAnOrdinaryChangeOfPricesIsPublished(t *testing.T) {
	pool := freshPool(t)
	before := pastWeek.AddDate(0, 0, -7)
	if err := weeklyWorkbook(t, pool, before, nationalWorkbook(t, before, nationalWeek(t)), nil); err != nil {
		t.Fatal(err)
	}
	rows := nationalWeek(t)
	changePrices(rows, "ETANOL", 1.10)
	// Twenty stations with a wild price are not a change of the fuel.
	changePrices(rows[:50], "GASOLINA COMUM", 1.9)
	if err := weeklyWorkbook(t, pool, pastWeek, nationalWorkbook(t, pastWeek, rows), nil); err != nil {
		t.Errorf("held: %v", err)
	}
}

// The known prices do not wait for a release that knows the new fuel.
func TestAWeekWithANewFuelIsPublishedWithoutIt(t *testing.T) {
	pool := freshPool(t)
	before := pastWeek.AddDate(0, 0, -7)
	if err := weeklyWorkbook(t, pool, before, nationalWorkbook(t, before, nationalWeek(t)), nil); err != nil {
		t.Fatal(err)
	}
	var told []string
	err := weeklyWorkbook(t, pool, pastWeek, nationalWorkbook(t, pastWeek, newFuel(nationalWeek(t))), func(weekly *Import) {
		weekly.Warn = func(_ context.Context, code, message string, _ ...any) { told = append(told, code+" "+message) }
	})
	if err != nil {
		t.Fatalf("held: %v", err)
	}
	if len(told) != 1 || told[0] != "official.new-product the week of 2025-11-16 was published: 30 rows left out" {
		t.Errorf("notices = %q", told)
	}
	if n := weekRows(t, pool, pastWeek); n != 600 {
		t.Errorf("%d prices were published, want the 600 of the known fuels", n)
	}
	if label := text(t, pool, "SELECT error_summary->'new_fuels'->>'FUEL X' FROM official_import_runs ORDER BY started_at DESC LIMIT 1"); label != "30" {
		t.Errorf("the run counts %s rows of the new fuel", label)
	}
}

// A workbook may carry a copy of its own sheet. Counted twice, the copy would hold
// the next ordinary week for its fall in rows.
func TestACopyOfTheSheetCountsOnce(t *testing.T) {
	pool := freshPool(t)
	before := pastWeek.AddDate(0, 0, -7)
	if err := weeklyWorkbook(t, pool, before, withCopiedSheet(t, nationalWorkbook(t, before, nationalWeek(t)), "sheet2"), nil); err != nil {
		t.Fatal(err)
	}
	if n := weekRows(t, pool, before); n != 600 {
		t.Errorf("%d prices were published, want each of the 600 once", n)
	}
	if n := text(t, pool, "SELECT error_summary->'admitted'->>'repeated-in-another-sheet' FROM official_import_runs"); n != "600" {
		t.Errorf("the run counts %s repeated rows", n)
	}
	if err := weeklyWorkbook(t, pool, pastWeek, nationalWorkbook(t, pastWeek, nationalWeek(t)), nil); err != nil {
		t.Errorf("the next ordinary week: %v", err)
	}
}

// withCopiedSheet adds a second sheet with the cells of the first one, in the part
// with this name.
func withCopiedSheet(t *testing.T, workbook []byte, part string) []byte {
	t.Helper()
	in, err := zip.NewReader(bytes.NewReader(workbook), int64(len(workbook)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	add := func(name string, body []byte) {
		file, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range in.File {
		open, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(open)
		if err != nil {
			t.Fatal(err)
		}
		switch file.Name {
		case "xl/worksheets/sheet1.xml":
			if part != "sheet1" {
				add("xl/worksheets/"+part+".xml", body)
			}
		case "xl/workbook.xml":
			body = bytes.Replace(body, []byte("</sheets>"), []byte(`<sheet name="DPC (2)" sheetId="2" r:id="rId2"/></sheets>`), 1)
		case "xl/_rels/workbook.xml.rels":
			body = bytes.Replace(body, []byte("</Relationships>"), []byte(`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/`+part+`.xml"/></Relationships>`), 1)
		}
		add(file.Name, body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func weekRows(t *testing.T, pool *pgxpool.Pool, start time.Time) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM official_station_prices p JOIN official_current_revisions c USING (revision_id) WHERE c.survey_start = $1", start)
}
