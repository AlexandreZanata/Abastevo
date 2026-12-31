package portalgen

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanRestNumbers reads the numbers that a pattern finds, without their punctuation.
func leanRestNumbers(t *testing.T, pattern *regexp.Regexp, text string) []int64 {
	t.Helper()
	numbers := []int64{}
	for _, found := range pattern.FindAllStringSubmatch(text, -1) {
		number, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(found[1]), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		numbers = append(numbers, number)
	}
	return numbers
}

// B-BR-SEO-81: the prices and the counts that a person reads, in the order of the paragraph.
func TestLeanContractOpeningAnswer(t *testing.T) {
	type in struct {
		Survey, Few bool
		Total       int
		Rows        []struct {
			Fuel           string
			Stations       int
			Sum, Low, High int64
		}
	}
	type out struct {
		Prices   []int64 `json:"prices"`
		Counts   []int64 `json:"counts"`
		Explains bool    `json:"explains"`
		Mean     bool    `json:"mean"`
	}
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		t.Fatal(err)
	}
	price, count := regexp.MustCompile(`R\$\x{00a0}([\d.]+,\d{3})`), regexp.MustCompile(` em ([\d.]+) postos?\b`)
	leancontract.Replay(t, "rest/opening-answer", func(c in) *out {
		g := &generator{}
		if c.Survey {
			g.latest = &enterpriseexport.Revision{SurveyStart: "2026-10-11", SurveyEnd: "2026-10-17"}
		}
		var rows []summaryRow
		for _, r := range c.Rows {
			row := summaryRow{Code: r.Fuel, Unit: "L", Stations: r.Stations, Min: r.Low, Max: r.High}
			row.Mean, row.HasMean = sampleMean(r.Sum, r.Stations)
			rows = append(rows, row)
		}
		text := g.openingAnswer(locales["pt-BR"], "em Natal (RN)", rows, c.Total, c.Few)
		if text == "" {
			return nil
		}
		for _, always := range []string{"11/10/2026 a 17/10/2026", "em Natal (RN)", "Fonte: ANP.", "Não é preço ao vivo."} {
			if !strings.Contains(text, always) {
				t.Fatalf("the paragraph lacks %q: %s", always, text)
			}
		}
		return &out{
			Prices: leanRestNumbers(t, price, text), Counts: leanRestNumbers(t, count, text),
			Explains: strings.Contains(text, "média precisa de pelo menos 5 postos") || strings.Contains(text, "Com menos de 5 postos não há média"),
			Mean:     strings.Contains(text, "Média calculada pelo Abastevo."),
		}
	})
}

// B-BR-SEO-84: the lines that the check of a release lets out, written as the release writes them.
func TestLeanContractStableSummary(t *testing.T) {
	type line struct {
		Stations  int
		Low, High int64
		Mean      *int64
		Page      string
	}
	files := map[string]FileDigest{"precos/mt/index.html": {}}
	path := filepath.Join(t.TempDir(), "resumos.csv")
	leancontract.Replay(t, "rest/stable-summary", func(lines []line) *int {
		rows := [][]string{}
		for _, l := range lines {
			mean, page := "", ""
			if l.Mean != nil {
				mean = decimalBRL(*l.Mean)
			}
			if l.Page != "" {
				page = seoSite + l.Page
			}
			rows = append(rows, []string{"2026-10-11", "2026-10-17", "state", "MT", "", "Mato Grosso", "ETHANOL", "L",
				strconv.Itoa(l.Stations), decimalBRL(l.Low), decimalBRL(l.High), mean, page, "https://source.invalid/", "sha256:0"})
		}
		body, _, err := writeCSV(stableSummaryColumns, rows)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		count, err := checkStableSummary(path, files, seoSite)
		if err != nil {
			return nil
		}
		return &count
	})
}

// B-BR-SEO-84: the page of a line, which has to be written in the same build.
func TestLeanContractSummaryPage(t *testing.T) {
	type in struct {
		Level                         string
		FuelLink, FuelPage, PlacePage bool
	}
	const fuel, city = "GASOLINE_REGULAR", "5107925"
	addresses := map[string][3]string{
		analytics.LevelNational:     {"BR", "/precos/gasolina-comum/", "/precos/"},
		analytics.LevelState:        {"MT", "/precos/gasolina-comum/mt/", "/precos/mt/"},
		analytics.LevelMunicipality: {city, "/precos/gasolina-comum/mt/sorriso/", "/precos/mt/sorriso/"},
	}
	leancontract.Replay(t, "rest/summary-page", func(c in) string {
		place, ok := addresses[c.Level]
		if !ok {
			t.Fatalf("unknown level %s", c.Level)
		}
		// The home page is always there: a fuel without an address must not lead to it.
		g := &generator{
			files:          map[string]FileDigest{"index.html": {}},
			fuelHubs:       map[string]fuelHubLink{},
			fuelStatePages: map[string]bool{areaKey(fuel, "MT"): c.FuelLink}, fuelCityPages: map[string]bool{areaKey(fuel, city): c.FuelLink},
			cities: map[string]*cityInfo{city: {Name: "Sorriso", UF: "MT", Route: "/precos/mt/sorriso/"}},
		}
		if c.FuelLink {
			g.fuelHubs[fuel] = fuelHubLink{Href: "/precos/gasolina-comum/"}
		}
		for i, written := range []bool{c.FuelPage, c.PlacePage} {
			if written {
				g.files[strings.TrimPrefix(place[i+1], "/")+"index.html"] = FileDigest{}
			}
		}
		summary := analytics.Summary{Fuel: fuel}
		summary.Geography.Level, summary.Geography.Code = c.Level, place[0]
		switch _, _, _, route := g.summaryPlace(summary); route {
		case "":
			return ""
		case place[1]:
			return "fuel"
		case place[2]:
			return "place"
		default:
			return route
		}
	})
}

// B-BR-MARKET-PORTAL-01: the price index and the link of one page.
func TestLeanContractMarketExchange(t *testing.T) {
	type in struct {
		Code, Page string
		Sampled    bool
		Landing    *string
	}
	type out struct {
		Index *string `json:"index"`
		Link  *string `json:"link"`
	}
	entry := func(routes map[string]string, code string) *string {
		if route, ok := routes[code]; ok {
			return &route
		}
		return nil
	}
	leancontract.Replay(t, "rest/market-exchange", func(c in) out {
		g := &generator{priceRoutes: map[string]string{}, marketRoutes: map[string]string{}}
		if c.Landing != nil {
			g.opts.MarketRoutes = map[string]string{c.Code: *c.Landing}
		}
		link := g.exchangeRoutes(c.Code, c.Page, c.Sampled)
		answer := out{Index: entry(g.priceRoutes, c.Code), Link: entry(g.marketRoutes, c.Code)}
		if (link == "") != (answer.Link == nil) || answer.Link != nil && *answer.Link != link || len(g.priceRoutes)+len(g.marketRoutes) > 2 {
			t.Fatalf("the page links %q and the release records %v", link, g.marketRoutes)
		}
		return answer
	})
}

// B-BR-MARKET-PORTAL-01: one wrong entry refuses the whole index of the landing.
func TestLeanContractMarketIndex(t *testing.T) {
	leancontract.Replay(t, "rest/market-index", func(entries [][2]string) bool {
		routes := map[string]string{}
		for _, entry := range entries {
			routes[entry[0]] = entry[1]
		}
		pages, err := marketDestinations(routes)
		if err == nil && len(pages) != len(routes) {
			t.Fatalf("%d pages for %d destinations", len(pages), len(routes))
		}
		return err == nil
	})
}
