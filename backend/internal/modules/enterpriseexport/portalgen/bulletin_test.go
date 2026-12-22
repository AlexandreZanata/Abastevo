package portalgen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// B-BR-SEO-13: the gasoline bulletin for the press.

func TestBulletinListsBreakTiesByNameAndNeverRepeatACity(t *testing.T) {
	t.Parallel()
	city := func(name string, mean int64) bulletinCity {
		return bulletinCity{Code: name, Name: name, Mean: mean}
	}
	ranked := rankBulletinCities([]bulletinCity{
		city("K", 6900), city("B", 6000), city("A", 6000), city("C", 6100), city("D", 6200),
		city("E", 6300), city("F", 6400), city("G", 6500), city("H", 6600), city("I", 6900), city("J", 6800),
	})
	names := func(rows []bulletinCity) string {
		out := []string{}
		for _, row := range rows {
			out = append(out, row.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(ranked); got != "A,B,C,D,E,F,G,H,J,I,K" {
		t.Errorf("ranked = %s", got)
	}
	lowest, highest := bulletinLists(ranked, 5)
	if names(lowest) != "A,B,C,D,E" || names(highest) != "I,K,J,H,G" {
		t.Errorf("lowest = %s, highest = %s", names(lowest), names(highest))
	}
	lowest, highest = bulletinLists(ranked[:7], 5)
	if names(lowest) != "A,B,C,D,E" || names(highest) != "G,F" {
		t.Errorf("short lists: lowest = %s, highest = %s", names(lowest), names(highest))
	}
	low, high := bulletinExtremes(rankBulletinCities([]bulletinCity{city("Z", 6100), city("Y", 6100), city("X", 6000)}))
	if low.Name != "X" || high.Name != "Y" {
		t.Errorf("extremes = %s, %s", low.Name, high.Name)
	}
}

func TestBulletinRouteIsReservedAndHasItsOwnFamily(t *testing.T) {
	t.Parallel()
	const slug = "boletim-gasolina"
	if isFuelSlug(slug) || knownUF(strings.ToUpper(slug)) {
		t.Fatalf("%q is also a fuel slug or a state code", slug)
	}
	if got := routeFamily(bulletinRoute); got != "boletim" {
		t.Errorf("routeFamily(%q) = %q", bulletinRoute, got)
	}
	if got, err := sitemapFamily(familyBulletin); err != nil || got != "precos" {
		t.Errorf("sitemapFamily(bulletin) = %q, %v", got, err)
	}
	if !pageIndexable(indexFacts{Family: familyBulletin, HasCurrentData: true}) || pageIndexable(indexFacts{Family: familyBulletin}) {
		t.Error("the bulletin indexation does not follow its data")
	}
}

// fifthVarzeaStation gives Várzea Grande the municipal minimum: its regular
// gasoline mean becomes (6050+6150+6250+6350+5950) ÷ 5 = 6,150.
func fifthVarzeaStation(stations *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
	base := (*stations)[6] // POSTO VARZEA 1
	extra := base
	extra.StationID, extra.DisplayName = ppID(15), "POSTO VARZEA 5"
	*stations = append(*stations, extra)
	*prices = append(*prices, enterpriseexport.Price{
		PriceID: "pp-15-3-GASOLINE_REGULAR", RevisionID: "00000000-0000-4000-b000-000000000903",
		StationID: ppID(15), FuelProduct: "GASOLINE_REGULAR", Unit: "L", AmountMilliBRL: 5950,
		Currency: "BRL", CollectedOn: "2026-10-13",
	})
}

func TestBulletinShowsTheLowestAndHighestCityMeanOfEachState(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, fifthVarzeaStation)
	pages := portalPages(t, out)
	page, ok := pages["precos/boletim-gasolina/index.html"]
	if !ok {
		t.Fatal("the bulletin was not generated")
	}
	head := parseHead(page)
	if head.Title != "Boletim da gasolina por estado – ANP 17/10/2026" || head.Robots != robotsIndexable || head.Canonical != seoSite+bulletinRoute {
		t.Errorf("head = %+v", head)
	}
	if !strings.Contains(head.Description, "na pesquisa ANP de 11/10 a 17/10/2026.") || !strings.Contains(head.Description, "Brasil: R$ 6,141 por litro.") {
		t.Errorf("description = %q", head.Description)
	}
	national := sectionAfter(page, "<h2>Brasil</h2>")
	if !strings.Contains(national, "<p>Média da amostra da gasolina comum no Brasil: <strong>R$ 6,141</strong> em 16 postos.</p>") {
		t.Errorf("national block = %s", plainText(national))
	}
	// Posição, Cidade, Média da amostra, Postos. Three cities rank: all fit the first list.
	for position, want := range map[string][]string{
		"1": {"1", "São Paulo (SP)", "R$ 6,000", "5"},
		"2": {"2", "Várzea Grande (MT)", "R$ 6,150", "5"},
		"3": {"3", "Cuiabá (MT)", "R$ 6,250", "6"},
	} {
		if got := tableRow(national, position); !reflect.DeepEqual(got, want) {
			t.Errorf("national row %s = %q, want %q", position, got, want)
		}
	}
	if strings.Contains(national, "Maiores médias") {
		t.Error("the highest list repeats cities of the lowest list")
	}
	states := sectionAfter(page, "<h2>Por estado</h2>")
	// Estado, Média do estado, Postos, Cidades comparadas, Menor média, Maior média.
	for name, want := range map[string][]string{
		"Mato Grosso (MT)": {"Mato Grosso (MT)", "R$ 6,205", "11", "2", "Várzea Grande — R$ 6,150", "Cuiabá — R$ 6,250"},
		"São Paulo (SP)":   {"São Paulo (SP)", "R$ 6,000", "5", "1", "—", "—"},
	} {
		if got := tableRow(states, name); !reflect.DeepEqual(got, want) {
			t.Errorf("state row %s = %q, want %q", name, got, want)
		}
	}
	for _, link := range []string{
		`<a href="/precos/gasolina-comum/mt/">Mato Grosso (MT)</a>`,
		`<a href="/precos/gasolina-comum/mt/varzea-grande/">Várzea Grande</a>`,
		`<a href="/precos/gasolina-comum/mt/cuiaba/">Cuiabá</a>`,
		`<a href="/precos/gasolina-comum/sp/sao-paulo/">São Paulo (SP)</a>`,
	} {
		if !strings.Contains(page, link) {
			t.Errorf("page lacks %s", link)
		}
	}
	cite := sectionAfter(page, "<h2>Como citar</h2>")
	if !strings.Contains(plainText(cite), "Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de 11/10/2026 a 17/10/2026. Médias da amostra calculadas pelo Abastevo: "+seoSite+bulletinRoute) {
		t.Errorf("citation = %s", plainText(cite))
	}
	main := page[strings.Index(page, `<main id="conteudo"`):strings.Index(page, "</main>")]
	if !strings.Contains(main, "Não é preço ao vivo nem estatística oficial da ANP.") {
		t.Error("the page does not say the means are not an ANP statistic")
	}
	for _, word := range []string{"esta semana", "hoje", "mais barat", "mais car"} {
		if strings.Contains(strings.ToLower(main), word) {
			t.Errorf("the bulletin says %q", word)
		}
	}

	const label = `href="/precos/boletim-gasolina/">Boletim da gasolina por estado</a>`
	for _, route := range []string{"precos/index.html", "precos/gasolina-comum/index.html", "precos/gasolina-comum/mt/index.html", "precos/etanol-ou-gasolina/index.html"} {
		if !strings.Contains(pages[route], label) {
			t.Errorf("%s does not link the bulletin", route)
		}
	}
	for _, route := range []string{"precos/diesel-s10/index.html", "precos/etanol/mt/index.html"} {
		if strings.Contains(pages[route], "/precos/boletim-gasolina/") {
			t.Errorf("%s links the gasoline bulletin", route)
		}
	}
	if !strings.Contains(readPortal(t, out, "sitemaps/portal-precos-pt-BR-1.xml"), "<loc>"+seoSite+bulletinRoute+"</loc>") {
		t.Error("the precos sitemap lacks the bulletin")
	}
	graph, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: seoSite})
	if err != nil {
		t.Fatalf("link graph: %v", err)
	}
	if graph.MinInbound["boletim"] < DefaultMinInboundLinks {
		t.Errorf("bulletin inbound links = %d", graph.MinInbound["boletim"])
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("strict verifier: %v", err)
	}
	if again := portalPages(t, generatePricePortal(t, fifthVarzeaStation)); again["precos/boletim-gasolina/index.html"] != page {
		t.Error("two builds of the same snapshot produced different bulletins")
	}
}

func TestBulletinNeedsTwoRankedCities(t *testing.T) {
	t.Parallel()
	if _, ok := portalPages(t, generatePricePortal(t, nil))["precos/boletim-gasolina/index.html"]; !ok {
		t.Fatal("Cuiabá and São Paulo rank, but the bulletin was not generated")
	}
	withoutSaoPaulo := func(_ *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		kept := (*prices)[:0]
		for _, price := range *prices {
			if price.FuelProduct == "GASOLINE_REGULAR" && price.StationID >= ppID(21) {
				continue
			}
			kept = append(kept, price)
		}
		*prices = kept
	}
	out := generatePricePortal(t, withoutSaoPaulo)
	pages := portalPages(t, out)
	if _, ok := pages["precos/boletim-gasolina/index.html"]; ok {
		t.Error("only Cuiabá ranks, but the bulletin was generated")
	}
	for route, body := range pages {
		if strings.Contains(body, "/precos/boletim-gasolina/") {
			t.Errorf("%s links a bulletin that does not exist", route)
		}
	}
}

func TestRegionalDriverCopyRequiresBothSurveyedCities(t *testing.T) {
	t.Parallel()
	const route = "precos/boletim-gasolina/index.html"
	short := portalPages(t, generatePricePortal(t, nil))[route]
	if strings.Contains(short, "Comparativo da Grande Cuiabá") {
		t.Fatal("insufficient second city")
	}
	full := portalPages(t, generatePricePortal(t, fifthVarzeaStation))[route]
	for _, phrase := range []string{"Comparativo da Grande Cuiabá", "Cuiabá (6 postos)", "Várzea Grande (5 postos)", "R$ 5,00 em 50 L", "sem o custo do desvio"} {
		if !strings.Contains(full, phrase) {
			t.Errorf("missing bulletin copy %q", phrase)
		}
	}
}
