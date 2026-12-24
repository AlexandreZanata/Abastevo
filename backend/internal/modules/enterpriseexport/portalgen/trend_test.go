package portalgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// trendWeeks is a calendar of n weeks ending at the newest survey of the price
// pages fixture.
func trendWeeks(n int) []enterpriseexport.PriceHistoryWeek {
	weeks := make([]enterpriseexport.PriceHistoryWeek, n)
	for i := range weeks {
		start := addDays("2026-10-11", -7*(n-1-i))
		weeks[i] = enterpriseexport.PriceHistoryWeek{SurveyStart: start, SurveyEnd: addDays(start, 6)}
	}
	return weeks
}

// trendPoints gives each listed week ten sellers at a mean of base plus the
// week index.
func trendPoints(base int64, weeks ...int) []enterpriseexport.PriceHistoryPoint {
	points := []enterpriseexport.PriceHistoryPoint{}
	for _, week := range weeks {
		mean := base + int64(week)
		points = append(points, enterpriseexport.PriceHistoryPoint{int64(week), 10, 10 * mean, mean - 100, mean + 100})
	}
	return points
}

func weekRange(from, to int) []int {
	out := []int{}
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

func trendSeries(level officialapp.SeriesLevel, area, fuel, unit string, points []enterpriseexport.PriceHistoryPoint) enterpriseexport.PriceHistorySeries {
	return enterpriseexport.PriceHistorySeries{Level: level, Area: area, Fuel: fuel, Unit: unit, Points: points}
}

// addPriceHistory binds a series file to the manifest of a fixture snapshot.
func addPriceHistory(t *testing.T, dir string, weeks []enterpriseexport.PriceHistoryWeek, series ...enterpriseexport.PriceHistorySeries) {
	t.Helper()
	var file bytes.Buffer
	points := 0
	for _, item := range series {
		raw, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		file.Write(append(raw, '\n'))
		points += len(item.Points)
	}
	if err := os.WriteFile(filepath.Join(dir, enterpriseexport.PriceHistoryFile), file.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var manifest enterpriseexport.Manifest
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(file.Bytes())
	manifest.Files = append(manifest.Files, enterpriseexport.FileDigest{
		Name: enterpriseexport.PriceHistoryFile, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Rows: len(series), Bytes: int64(file.Len()),
	})
	manifest.Sources.PriceHistory = &enterpriseexport.PriceHistoryPin{
		Kind: enterpriseexport.PriceHistoryKind, Weeks: weeks, Series: len(series), Points: points,
	}
	writeJSON(t, filepath.Join(dir, "manifest.json"), manifest)
}

func generateTrendPortal(t *testing.T, weeks int, series ...enterpriseexport.PriceHistorySeries) (string, map[string]string) {
	t.Helper()
	dir := writePricePagesSnapshot(t, nil)
	if series != nil {
		addPriceHistory(t, dir, trendWeeks(weeks), series...)
	}
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: dir, OutputDir: out, Indexable: true, SiteURL: seoSite, LandingURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	return out, portalPages(t, out)
}

func trendBlock(t *testing.T, pages map[string]string, path string) string {
	t.Helper()
	body, ok := pages[path]
	if !ok {
		t.Fatalf("page %s was not generated", path)
	}
	start := strings.Index(body, "data-price-trend")
	if start < 0 {
		return ""
	}
	return body[start : start+strings.Index(body[start:], "</section>")]
}

func TestFuelPagesShowTheYearOfTheSeries(t *testing.T) {
	t.Parallel()
	all := weekRange(0, 59)
	out, pages := generateTrendPortal(t, 60,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "L", trendPoints(5000, all...)),
		trendSeries(officialapp.SeriesCountry, "", "ETHANOL", "L", trendPoints(4000, all...)),
		trendSeries(officialapp.SeriesCountry, "", "DIESEL_S10", "L", trendPoints(6000, all...)),
		trendSeries(officialapp.SeriesState, "51", "GASOLINE_REGULAR", "L", trendPoints(5200, all...)),
		trendSeries(officialapp.SeriesCity, ppCuiaba, "GASOLINE_REGULAR", "L", trendPoints(5300, all...)),
	)
	// The window is the newest 52 weeks: weeks 8 to 59.
	block := plainText(trendBlock(t, pages, "precos/gasolina-comum/index.html"))
	for _, want := range []string{
		"Brasil", "todos os postos pesquisados pela ANP", "52 de 52", "R$ 5,059", "11/10/2026", "R$ 5,008", "subiu R$ 0,051", "por litro",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("Brazil block misses %q: %s", want, block)
		}
	}
	if strings.Contains(block, "R$ 5,007") {
		t.Errorf("a week older than 52 weeks is in the block: %s", block)
	}
	for path, want := range map[string]string{
		"precos/gasolina-comum/mt/index.html":           "R$ 5,259",
		"precos/gasolina-comum/mt/cuiaba/index.html":    "R$ 5,359",
		"precos/etanol/index.html":                      "R$ 4,059",
		"precos/diesel-s10/index.html":                  "R$ 6,059",
		"en/fuel-prices/regular-gasoline/index.html":    "R$ 5.059",
		"en/fuel-prices/regular-gasoline/mt/index.html": "R$ 5.259",
		"es/precios/gasolina-comun/index.html":          "R$ 5,059",
		"es/precios/gasolina-comun/mt/index.html":       "R$ 5,259",
	} {
		block := trendBlock(t, pages, path)
		if !strings.Contains(plainText(block), want) {
			t.Errorf("%s misses %q: %s", path, want, plainText(block))
		}
		for _, mark := range []string{"<svg", `role="img"`, "aria-label=", "<path"} {
			if !strings.Contains(block, mark) {
				t.Errorf("%s: chart misses %s", path, mark)
			}
		}
		if strings.Contains(block, "style=") || strings.Contains(block, "<script") {
			t.Errorf("%s: inline style or script in the chart", path)
		}
		if len(block) > 6<<10 {
			t.Errorf("%s: the block has %d bytes", path, len(block))
		}
	}
	if english := plainText(trendBlock(t, pages, "en/fuel-prices/regular-gasoline/index.html")); !strings.Contains(english, "every station surveyed by ANP") {
		t.Errorf("the English block is not in English: %s", english)
	}
	// No series for this fuel in this state: no block.
	if block := trendBlock(t, pages, "precos/etanol/mt/index.html"); block != "" {
		t.Errorf("block without a series: %s", block)
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestTrendLineBreaksAtGapsAndNeedsTwoWeeks(t *testing.T) {
	t.Parallel()
	weeks := append(append(weekRange(0, 3), 6), weekRange(8, 9)...)
	_, pages := generateTrendPortal(t, 10,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "L", trendPoints(5000, weeks...)),
		trendSeries(officialapp.SeriesCountry, "", "ETHANOL", "L", trendPoints(4000, 9)),
	)
	block := trendBlock(t, pages, "precos/gasolina-comum/index.html")
	// The first path is the grid, the second the line.
	line := strings.Split(block, `<path d="`)[2]
	line = line[:strings.Index(line, `"`)]
	// Three runs: weeks 0 to 3, week 6 alone and weeks 8 to 9.
	if got := strings.Count(line, "M"); got != 3 {
		t.Errorf("runs = %d in %q", got, line)
	}
	if !strings.Contains(plainText(block), "7 de 52") {
		t.Errorf("shown weeks: %s", plainText(block))
	}
	if block := trendBlock(t, pages, "precos/etanol/index.html"); block != "" {
		t.Errorf("a single week has no block: %s", block)
	}
}

func TestPagesWithoutSeriesForThemAreUnchanged(t *testing.T) {
	t.Parallel()
	_, without := generateTrendPortal(t, 0)
	// A series of a unit that no page shows changes nothing.
	_, with := generateTrendPortal(t, 10,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "M3", trendPoints(5000, weekRange(0, 9)...)))
	if len(without) != len(with) {
		t.Fatalf("pages: %d and %d", len(without), len(with))
	}
	for path, body := range without {
		if with[path] != body {
			t.Errorf("%s changed", path)
		}
	}
}

func TestDamagedSeriesStopsTheBuild(t *testing.T) {
	t.Parallel()
	dir := writePricePagesSnapshot(t, nil)
	addPriceHistory(t, dir, trendWeeks(3), trendSeries(officialapp.SeriesCountry, "", "ETHANOL", "L", trendPoints(4000, 0, 1, 2)))
	if err := os.WriteFile(filepath.Join(dir, enterpriseexport.PriceHistoryFile), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(Options{SnapshotDir: dir, OutputDir: filepath.Join(t.TempDir(), "portal")}); err == nil {
		t.Fatal("a series that does not match the manifest was published")
	}
}
