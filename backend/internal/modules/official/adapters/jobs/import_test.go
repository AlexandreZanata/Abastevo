package jobs

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

func TestPadSourceCNPJRestoresLostLeadingZeros(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"198451000185", "00198451000185"},
		{"61602199002409", "61602199002409"},
		{"04.218.406/0001-04", "04.218.406/0001-04"},
		{"12ABC34501DE35", "12ABC34501DE35"},
		{"", ""},
	} {
		if got := padSourceCNPJ(tc.raw); got != tc.want {
			t.Errorf("padSourceCNPJ(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	// Two zeros at most, and only when the check digits prove the number.
	for _, raw := range []string{"198451000186", "18451000185", "1", "4218406000105"} {
		if got := padSourceCNPJ(raw); got != raw {
			t.Errorf("padSourceCNPJ(%q) = %q, want it unchanged", raw, got)
		}
	}
	if _, err := kernel.ParseCNPJ(padSourceCNPJ("198451000185")); err != nil {
		t.Errorf("padded real CNPJ rejected: %v", err)
	}
	if _, err := kernel.ParseCNPJ(padSourceCNPJ("04.218.406/0001-04")); err != nil {
		t.Errorf("formatted CNPJ rejected: %v", err)
	}
}

func TestSourcePriceTextAcceptsANPDecimal(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"5.59", "5,59"},
		{"5,59", "5,59"},
		{"100", "100"},
		{"1.234,56", "1.234,56"},
		{"1.2.3", "1.2.3"},
	} {
		if got := sourcePriceText(tc.raw); got != tc.want {
			t.Errorf("sourcePriceText(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestAdmitFloatNoiseGoldenVectors(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		ok         bool
	}{
		{"4,0199999999999996", "4,020", true},
		{"5,1100000000000003", "5,110", true},
		{"8,0399999999999991", "8,040", true},
		{"5,5999", "", false},
		{"5,9999", "", false},
		{"5,999", "", false},
		{"5,59", "", false},
		{"-4,0199999999999996", "", false},
		{"4,01999999999999960001", "", false},
		{"1.234,0199999999999996", "", false},
		{"4,0199999999999996e3", "", false},
		{"NaN", "", false},
		{"", "", false},
	} {
		got, ok := admitFloatNoise(tc.text)
		if got != tc.want || ok != tc.ok {
			t.Errorf("admitFloatNoise(%q) = %q, %v; want %q, %v", tc.text, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNormalizeRowAdmitsWorkbookFloatNoiseWithRawText(t *testing.T) {
	var tally odomain.QuarantineTally
	row := anp.Row{Number: 7, Cells: map[string]string{
		"product": "GASOLINA COMUM", "unit": "R$ / litro", "price": "4.0199999999999996",
		"cnpj": "04.218.406/0001-04", "collected_on": "2026-10-20",
	}}
	out, ok := normalizeRow(row, &tally)
	if !ok || out.Row.AmountMilli != 4020 || out.Row.RawText != "4.0199999999999996" {
		t.Fatalf("float noise not admitted exactly: ok=%v row=%+v", ok, out.Row)
	}
	if tally.Total() != 0 || tally.Admitted["float-noise"] != 1 {
		t.Fatalf("float-noise admission not recorded apart from quarantine: %+v", tally)
	}
}

func TestNormalizeRowStillQuarantinesRealOverPrecision(t *testing.T) {
	var tally odomain.QuarantineTally
	row := anp.Row{Number: 8, Cells: map[string]string{
		"product": "GASOLINA COMUM", "unit": "R$ / litro", "price": "5.5999",
		"cnpj": "04.218.406/0001-04", "collected_on": "2026-10-20",
	}}
	if _, ok := normalizeRow(row, &tally); ok {
		t.Fatal("real over-precision price admitted")
	}
	if tally.Counts["over-precision"] != 1 || len(tally.Admitted) != 0 {
		t.Fatalf("over-precision not quarantined: %+v", tally)
	}
}

func TestNormalizeRowReadsTheNames(t *testing.T) {
	for name, tc := range map[string]struct {
		cells        map[string]string
		legal, trade string
	}{
		"both names":      {map[string]string{"legal_name": "GAS UM LTDA", "trade_name": "GAS DO CENTRO"}, "GAS UM LTDA", "GAS DO CENTRO"},
		"no trade name":   {map[string]string{"legal_name": "GAS UM LTDA", "trade_name": " "}, "GAS UM LTDA", ""},
		"cell with error": {map[string]string{"legal_name": "GAS UM LTDA", "trade_name": anp.ErrorMark + "#N/A"}, "GAS UM LTDA", ""},
		"no names":        {nil, "", ""},
	} {
		cells := map[string]string{"product": "GLP", "unit": "R$ / 13 kg", "price": "105.5", "cnpj": "04.218.406/0001-04", "collected_on": "2026-10-20"}
		for title, value := range tc.cells {
			cells[title] = value
		}
		var tally odomain.QuarantineTally
		if out, ok := normalizeRow(anp.Row{Number: 11, Cells: cells}, &tally); !ok || out.Legal != tc.legal || out.Trade != tc.trade {
			t.Errorf("%s: %v %q / %q", name, ok, out.Legal, out.Trade)
		}
	}
}

func TestNormalizeRowReadsOnlyCertainPrices(t *testing.T) {
	for _, tc := range []struct {
		product, unit, price string
		milli                int64
		reason               string
	}{
		{"GASOLINA COMUM", "R$ / litro", "7,49", 7490, ""},
		{"GASOLINA COMUM", "R$ / litro", "R$ 7,49", 7490, ""},
		{"GASOLINA COMUM", "R$ / litro", "R$\u00a07,49", 7490, ""},
		{"GASOLINA COMUM", "R$ / litro", "5.999", 5999, ""},
		{"GLP", "R$ / 13 kg", "110.500", 110500, ""},
		{"GASOLINA COMUM", "R$ / litro", "7.490,00", 0, "over-range"},
		{"GLP", "R$ / 13 kg", "1.105,00", 0, "over-range"},
		{"GASOLINA COMUM", "R$ / litro", "1.234", 0, "implausible-price"},
		{"GASOLINA COMUM", "R$ / litro", "599", 0, "implausible-price"},
		{"GASOLINA COMUM", "R$ / litro", "1,499", 0, "implausible-price"},
		{"GLP", "R$ / 13 kg", "7,49", 0, "implausible-price"},
		{"GLP", "R$ / kg", "8,49", 0, "unit-mismatch"},
		{"GLP", "", "105", 0, "unit-mismatch"},
		{"ETANOL", "R$ / m³", "4,29", 0, "unit-mismatch"},
		{"GNV", "R$ / m³", "4,79", 4790, ""},
		{"OLEO DIESEL", "R$ / litro", "5,99", 0, "ambiguous-product"},
		{"", "R$ / litro", "5,99", 0, "unknown-fuel-label"},
	} {
		var tally odomain.QuarantineTally
		out, ok := normalizeRow(anp.Row{Number: 11, Cells: map[string]string{
			"product": tc.product, "unit": tc.unit, "price": tc.price, "cnpj": "04.218.406/0001-04", "collected_on": "46315",
		}}, &tally)
		if ok != (tc.reason == "") || out.Row.AmountMilli != tc.milli || !ok && tally.Counts[tc.reason] != 1 {
			t.Errorf("%s %q %q = %v %d %v, want %d %q", tc.product, tc.unit, tc.price, ok, out.Row.AmountMilli, tally.Counts, tc.milli, tc.reason)
		}
	}
	var tally odomain.QuarantineTally
	if _, ok := normalizeRow(anp.Row{Cells: map[string]string{"product": "Gasolina  Podium"}}, &tally); ok || tally.NewFuels["GASOLINA PODIUM"] != 1 || tally.Total() != 0 {
		t.Errorf("a label in no list: %+v", tally)
	}
}

func TestParseCollected(t *testing.T) {
	for _, tc := range []struct{ text, day, monthFirst, reason string }{
		{"46315", "2026-10-20", "", ""},
		{"46315.4375", "2026-10-20", "", ""},
		{"2026-10-20", "2026-10-20", "", ""},
		{"2026-10-20T10:30:00", "2026-10-20", "", ""},
		{"07/06/2026", "2026-06-07", "2026-07-06", ""},
		{"7/6/2026", "2026-06-07", "2026-07-06", ""},
		{"20/10/2026 10:30", "2026-10-20", "", ""},
		{"10/20/2026", "", "2026-10-20", ""},
		{"", "", "", "missing-date"},
		{"20-10-2026", "", "", "invalid-date"},
		{"31/02/2026", "", "", "invalid-date"},
		{"60", "", "", "invalid-date"},
	} {
		day, monthFirst, reason := parseCollected(tc.text)
		if dayOrNothing(day) != tc.day || dayOrNothing(monthFirst) != tc.monthFirst || reason != tc.reason {
			t.Errorf("parseCollected(%q) = %s, %s, %q", tc.text, dayOrNothing(day), dayOrNothing(monthFirst), reason)
		}
	}
}

func dayOrNothing(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(time.DateOnly)
}

// Every shared file gives the rows of the original one, or the code that holds it
// (contracts/testdata/anp-source/cases).
func TestSharedCasesGiveTheSameRows(t *testing.T) {
	const dir = "../../../../../../contracts/testdata/anp-source/cases/"
	var index struct {
		Week struct {
			First string `json:"first_day"`
			Last  string `json:"last_day"`
		} `json:"week"`
		Files []struct{ File, Hold string } `json:"files"`
		Rows  []sharedRow                   `json:"rows"`
	}
	raw, err := os.ReadFile(dir + "cases-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	start, startErr := time.Parse(time.DateOnly, index.Week.First)
	end, endErr := time.Parse(time.DateOnly, index.Week.Last)
	if startErr != nil || endErr != nil || len(index.Files) < 20 {
		t.Fatalf("index: %v, %v, %d files", startErr, endErr, len(index.Files))
	}
	for _, file := range index.Files {
		t.Run(file.File, func(t *testing.T) {
			data, err := os.ReadFile(dir + file.File)
			if err != nil {
				t.Fatal(err)
			}
			week := readSheet(anp.Parser{Limits: anp.DefaultLimits()}, data)
			week.keepWindow(start, end)
			verdict := odomain.ReviewWeek(odomain.WeekFacts{
				Sheet: week.tally.Found, Staged: int64(len(week.rows)), Quarantined: week.tally.Counts, NewFuelRows: int64(len(week.tally.NewFuels)),
			})
			if file.Hold != "" {
				if verdict.Publish || verdict.Reason != file.Hold {
					t.Errorf("verdict = %+v, want %s", verdict, file.Hold)
				}
				return
			}
			if !verdict.Publish {
				t.Fatalf("held: %s", odomain.ExplainFindings(verdict.Findings))
			}
			var got []sharedRow
			for _, row := range week.rows {
				city, _ := municipalities.ByCode(row.City)
				got = append(got, sharedRow{row.CNPJ, row.City, city.UF, row.Row.Product, row.Row.Unit, row.Row.AmountMilli, row.Row.CollectedOn.Format(time.DateOnly)})
			}
			if !slices.Equal(got, index.Rows) {
				t.Errorf("rows = %v", got)
			}
			if week.tally.Admitted["cnpj-padded"] != 3 {
				t.Errorf("%d padded CNPJs, want the 3 of the first station", week.tally.Admitted["cnpj-padded"])
			}
		})
	}
}

type sharedRow struct {
	CNPJ        string `json:"cnpj"`
	CityCode    string `json:"city_code"`
	State       string `json:"state"`
	Product     string `json:"product"`
	Unit        string `json:"unit"`
	Price       int64  `json:"price_thousandths"`
	CollectedOn string `json:"collected_on"`
}

// The workbook with the real titles, states and units of ANP has to be read in
// full: a name that the contract lacks would hold every week.
func TestTheRealLayoutHasNothingAgainstIt(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../contracts/testdata/map/anp-station-prices-real-layout-v1.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	check := CheckWorkbook(anp.Parser{Limits: anp.DefaultLimits()}, raw)
	if check.Rows != 3 || len(check.Findings) != 0 || len(check.Aside) != 0 || len(check.NewFuels) != 0 || check.UnknownColumns != 0 ||
		check.UnknownCities != 0 || check.Start.Format(time.DateOnly) != "2026-10-11" {
		t.Errorf("check = %+v", check)
	}
}

func TestCheckWorkbookTellsTheReasonsOfTheReview(t *testing.T) {
	const dir = "../../../../../../contracts/testdata/anp-source/cases/"
	for file, want := range map[string]string{
		"original.xlsx": "", "price-twice.xlsx": odomain.HoldAmbiguousColumn, "unit-kilogram.xlsx": odomain.HoldUnitMismatch,
		"summary.xlsx": odomain.HoldSummaryFile, "format-pdf.bin": odomain.HoldUnreadableFormat,
	} {
		raw, err := os.ReadFile(dir + file)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if findings := CheckWorkbook(anp.Parser{Limits: anp.DefaultLimits()}, raw).Findings; len(findings) > 0 {
			got = findings[0].Code
		}
		if got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
}
