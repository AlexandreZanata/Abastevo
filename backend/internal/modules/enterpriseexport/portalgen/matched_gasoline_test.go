package portalgen

import (
	"math"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

func TestMatchedGasolinePageSeparatesReturningStationsFromChangedSample(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, func(stations *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		next := (*stations)[0]
		next.StationID = ppID(7)
		next.DisplayName = "POSTO NOVO"
		*stations = append(*stations, next)
		for i, p := range *prices {
			if p.StationID == ppID(6) && p.RevisionID == ppID(902) && p.FuelProduct == parityGasoline {
				// Replace one station without changing the sample size.
				(*prices)[i].StationID = ppID(7)
			}
		}
		// ANP surveyed this one in both weeks, and it is in no list of the site (B-BR-SEO-70).
		suspended := (*stations)[0]
		suspended.StationID, suspended.DisplayName, suspended.OperationStatus = ppID(8), "POSTO SUSPENSO", "suspended"
		*stations = append(*stations, suspended)
		for _, week := range []struct {
			revision, day string
			amount        int64
		}{{ppID(902), "2026-10-06", 3000}, {ppID(903), "2026-10-13", 9900}} {
			*prices = append(*prices, enterpriseexport.Price{
				PriceID: "suspended-" + week.day, RevisionID: week.revision, StationID: suspended.StationID,
				FuelProduct: parityGasoline, Unit: "L", Currency: "BRL", CollectedOn: week.day, AmountMilliBRL: week.amount,
			})
		}
	})
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	pages := portalPages(t, out)
	const route = "precos/gasolina-comum/mt/cuiaba/index.html"
	for path, body := range pages {
		if path != route && strings.Contains(body, "O que mudou nos mesmos postos?") {
			t.Errorf("unexpected matched group on %s", path)
		}
	}
	// The methodology and the rule of the complete sample name this group.
	if text := pages["metodologia/index.html"]; !strings.Contains(text, "postos presentes nas duas pesquisas") || !strings.Contains(text, "variação da amostra completa só é calculada quando os postos são os mesmos") {
		t.Error("the methodology does not explain the group of returning stations")
	}
	page := pages[route]
	if !strings.Contains(page, "Variação da amostra completa apenas com os mesmos postos") {
		t.Error("the caption does not say that the variation is of the complete sample")
	}
	if strings.Contains(page, "por isso não calculamos variação") {
		t.Fatal("contradictory page summary")
	}
	if row := tableRow(sectionAfter(page, "<h2>Comparação com a pesquisa anterior</h2>"), "Gasolina comum"); len(row) != 6 || row[1] != "6 → 6" || row[4] != "antes R$ 6,150" {
		t.Fatalf("full sample changed: %v", row)
	}

	_, section, found := strings.Cut(page, `id="postos-em-comum"`)
	if !found {
		t.Fatal("missing matched section")
	}
	page, _, _ = strings.Cut(section, "</section>")
	for _, want := range []string{"O que mudou nos mesmos postos?", "Dos postos desta página, 5 têm preço de gasolina comum nas duas pesquisas da ANP.", "04/10/2026 a 10/10/2026", "11/10/2026 a 17/10/2026", "R$ 6,100", "R$ 6,200", "Alta de R$ 0,100/L", "<dd>5</dd>", "0,5%", "Abastevo", "ANP"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestMatchedGasolineClassification(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		amounts        []int64
		result         string
		up, down, flat int
	}{
		{"exact rise", []int64{6030, 6030, 6030, 6030, 6030}, "Alta", 5, 0, 0},
		{"exact fall", []int64{5970, 5970, 5970, 5970, 5970}, "Queda", 0, 5, 0},
		{"small movements", []int64{6001, 5999, 6000, 6002, 6000}, "Variação abaixo de 0,5%", 2, 1, 2},
		{"same", []int64{6000, 6000, 6000, 6000, 6000}, "Variação abaixo de 0,5%", 0, 0, 5},
		{"one spike", []int64{6200, 6000, 6000, 6000, 6000}, "", 1, 0, 4},
		{"rounding would suggest a rise", []int64{6029, 6030, 6030, 6030, 6030}, "", 5, 0, 0},
		{"one dip", []int64{6000, 6000, 5850, 6000, 6000}, "", 0, 1, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := make([]gasolinePair, len(tc.amounts))
			for i, v := range tc.amounts {
				group[i] = gasolinePair{6000, v}
			}
			got := readGasolineGroup(group)
			if got == nil || got.Result != tc.result || got.Up != tc.up || got.Down != tc.down || got.Same != tc.flat || got.Count != len(group) {
				t.Fatalf("reading = %+v", got)
			}
			if tc.result == "" && (got.Before != 0 || got.After != 0) {
				t.Fatal("unstable group exposes means")
			}
		})
	}
	for _, bad := range [][]gasolinePair{
		nil,
		{{6000, 6000}, {6000, 6000}, {6000, 6000}, {6000, 6000}},
		{{6000, 0}, {6000, 6000}, {6000, 6000}, {6000, 6000}, {6000, 6000}},
		{{6000, math.MaxInt64}, {6000, 6000}, {6000, 6000}, {6000, 6000}, {6000, 6000}},
	} {
		if got := readGasolineGroup(bad); got != nil {
			t.Fatalf("unexpected reading %+v", got)
		}
	}
}

func TestMatchedGasolineOnlyAdjacentSurveyWeeks(t *testing.T) {
	t.Parallel()
	_, r, _ := pricePagesFixture()
	if !adjacentSurveys(&r[1], &r[2]) {
		t.Fatal("missed adjacent surveys")
	}
	if adjacentSurveys(nil, &r[1]) || adjacentSurveys(&r[1], nil) || adjacentSurveys(&r[0], &r[2]) || adjacentSurveys(&r[1], &r[1]) || adjacentSurveys(&r[2], &r[1]) {
		t.Fatal("bridged gaps or revisions")
	}
	r[2].SurveyEnd = "2026-10-16"
	if adjacentSurveys(&r[1], &r[2]) {
		t.Fatal("partial week")
	}
}

func TestMatchedGasolineDoesNotCallAnUnstableDirection(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, func(_ *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		kept := []enterpriseexport.Price{}
		for _, p := range *prices {
			if p.RevisionID == ppID(902) && p.FuelProduct == parityGasoline {
				if p.StationID == ppID(6) {
					continue
				}
				if p.StationID != ppID(1) {
					p.AmountMilliBRL += 100
				}
				if p.StationID == ppID(1) {
					p.AmountMilliBRL = 5500
				}
			}
			kept = append(kept, p)
		}
		*prices = kept
	})
	body := portalPages(t, out)["precos/gasolina-comum/mt/cuiaba/index.html"]
	_, section, _ := strings.Cut(body, `id="postos-em-comum"`)
	section, _, _ = strings.Cut(section, "</section>")
	if !strings.Contains(section, "mostramos só as contagens") || !strings.Contains(section, "<dd>4</dd>") || strings.Contains(section, "R$") || strings.Contains(section, "<h3>") {
		t.Errorf("unexpected unstable group %q", section)
	}
}

func TestMatchedGasolineSkipsUnchangedAndSmallSamples(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	for path, body := range portalPages(t, out) {
		if strings.Contains(body, `id="postos-em-comum"`) {
			t.Errorf("unexpected group in %s", path)
		}
	}
}

func TestMatchedGasolineUsesOnlyLatestValidLitrePrices(t *testing.T) {
	t.Parallel()
	stations, revs, prices := pricePagesFixture()
	registry := map[string]enterpriseexport.Station{}
	for _, s := range stations {
		registry[s.StationID] = s
	}
	p := enterpriseexport.Price{PriceID: "later", RevisionID: ppID(902), StationID: ppID(1), FuelProduct: parityGasoline, Unit: "L", Currency: "BRL", CollectedOn: "2026-10-09", AmountMilliBRL: 5999}
	prices = append(prices, p)
	p.CollectedOn = "2026-10-10"
	p.AmountMilliBRL = 8900
	p.Currency = "USD"
	prices = append(prices, p)
	p.Currency = "BRL"
	p.Unit = "KG"
	prices = append(prices, p)
	p.Unit = "L"
	p.CollectedOn = "2026-10-11"
	prices = append(prices, p)
	g := generator{previous: &revs[1], latest: &revs[2]}
	prior, err := g.priorGasoline(enterpriseexport.Snapshot{Prices: prices}, registry)
	if err != nil || len(prior) != 10 || prior[ppID(1)] != 5999 {
		t.Fatalf("prior %v, %v", prior, err)
	}
	// One week is missing between the two surveys.
	g.previous = &revs[0]
	if prior, err := g.priorGasoline(enterpriseexport.Snapshot{Prices: prices}, registry); err != nil || prior != nil {
		t.Fatalf("prior over a gap %v, %v", prior, err)
	}
}

// The group is read only when it comes from the same stations as the row above it.
func TestMatchedGasolineNeedsTheSampleOfItsRow(t *testing.T) {
	t.Parallel()
	prior, current := map[string]int64{}, []observation{}
	for i := 1; i <= minMunicipality; i++ {
		prior[ppID(i)] = 6000
		current = append(current, observation{price: enterpriseexport.Price{StationID: ppID(i), AmountMilliBRL: 6100}})
	}
	for stations, matched := range map[int]bool{len(current): true, len(current) + 1: false} {
		view := &comparisonView{Rows: []comparisonRow{{Code: parityGasoline, CurrentStations: stations}}}
		view.matchGasoline(current, prior)
		if (view.Matched != nil) != matched {
			t.Errorf("row of %d stations and %d prices: %+v", stations, len(current), view.Matched)
		}
	}
}

// Public ANP survey for Brasília, 6–12 and 13–19 December 2026.
// Only the matched price pairs, in milli-BRL per litre, sorted by price.
// Sources and hand calculation in docs/enterprise/portal-routes.md.
func TestMatchedGasolineBrasiliaSurvey(t *testing.T) {
	t.Parallel()
	pairs := []gasolinePair{
		{5830, 6270}, {5860, 6480}, {5860, 6480}, {5860, 6480}, {5860, 6490},
		{5890, 6490}, {5890, 6550}, {5950, 6330}, {5950, 6490}, {5970, 6330},
		{6090, 6590}, {6090, 6690}, {6120, 6540}, {6130, 6550}, {6150, 6490},
		{6150, 6550}, {6170, 6580}, {6170, 6590}, {6180, 6180}, {6180, 6530},
		{6180, 6550}, {6180, 6550}, {6180, 6550}, {6180, 6550}, {6180, 6550},
		{6180, 6580}, {6180, 6580}, {6180, 6590}, {6190, 6590}, {6190, 6690},
		{6240, 6190}, {6240, 6190}, {6290, 6490}, {6470, 6540}, {6480, 6540},
		{6480, 6580}, {6530, 6580}, {6550, 6480}, {6550, 6480}, {6550, 6480},
		{6550, 6550}, {6570, 6570}, {6590, 6590}, {6690, 6550}, {6690, 6550},
		{6690, 6560}, {6690, 6560},
	}
	want := matchedGasoline{Count: 47, Up: 34, Down: 9, Same: 4, Result: "Alta", Before: 6234, After: 6509, Difference: 275}
	if got := readGasolineGroup(pairs); got == nil || *got != want {
		t.Fatalf("Brasília reading = %+v, want %+v", got, want)
	}
}
