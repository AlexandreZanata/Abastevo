package portalgen

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

const guideLink = `<a href="/pesquisa-com-ia/">Como usar e citar estes dados</a>`

var citationLine = regexp.MustCompile(`(?s)<p data-citation>(.*?)</p>`)

// citationOf is the text a reader copies from the source line, "" without one.
func citationOf(t *testing.T, path, body string) string {
	t.Helper()
	found := citationLine.FindAllStringSubmatch(body, -1)
	if len(found) > 1 {
		t.Errorf("%s has %d citations", path, len(found))
	}
	if len(found) == 0 {
		return ""
	}
	return strings.TrimSpace(htmlTag.ReplaceAllString(found[0][1], ""))
}

func TestSourceLineIsTheCitationOfThePage(t *testing.T) {
	t.Parallel()
	pages := portalPages(t, generatePricePortal(t, nil))
	pt := "Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de 11/10/2026 a 17/10/2026."
	en := "Source: ANP, Levantamento de Preços de Combustíveis (fuel price survey), Oct 11, 2026 to Oct 17, 2026."
	es := "Fuente: ANP, Levantamento de Preços de Combustíveis (encuesta de precios de combustibles), 11/10/2026 al 17/10/2026."
	for route, start := range map[string]string{
		"/precos/": pt + " Média calculada pelo Abastevo. Disponível em: ", "/precos/mt/": pt + " Média calculada pelo Abastevo. Disponível em: ",
		"/precos/mt/cuiaba/":      pt + " Média calculada pelo Abastevo. Disponível em: ",
		"/precos/gasolina-comum/": pt + " Média calculada pelo Abastevo. Disponível em: ", "/precos/gasolina-comum/mt/": pt + " Média calculada pelo Abastevo. Disponível em: ",
		"/precos/gasolina-comum/mt/cuiaba/": pt + " Média calculada pelo Abastevo. Disponível em: ", "/precos/etanol-ou-gasolina/": pt + " Média calculada pelo Abastevo. Disponível em: ",
		// No mean on the page: a small city and a fuel with 2 stations.
		"/precos/mt/varzea-grande/": pt + " Disponível em: ", "/precos/gnv/": pt + " Disponível em: ", "/dados/": pt + " Média calculada pelo Abastevo. Disponível em: ",
		"/en/fuel-prices/": en + " Mean calculated by Abastevo. Available at: ", "/en/fuel-prices/mt/cuiaba/": en + " Mean calculated by Abastevo. Available at: ",
		"/en/fuel-prices/mt/varzea-grande/": en + " Available at: ", "/en/data/": en + " Mean calculated by Abastevo. Available at: ",
		"/es/precios/": es + " Promedio calculado por Abastevo. Disponible en: ", "/es/precios/gasolina-comun/mt/": es + " Promedio calculado por Abastevo. Disponible en: ",
	} {
		path := strings.TrimPrefix(route, "/") + "index.html"
		body := pages[path]
		if got, want := citationOf(t, path, body), start+seoSite+route+"."; got != want {
			t.Errorf("%s\n got %s\nwant %s", path, got, want)
		}
		portuguese := !strings.HasPrefix(route, "/en/") && !strings.HasPrefix(route, "/es/")
		if strings.Contains(body, guideLink) != portuguese {
			t.Errorf("%s: guide link %v", path, !portuguese)
		}
	}
	// The bulletin keeps its own line and its permanent address.
	bulletin := pages["precos/boletim-gasolina/index.html"]
	if citationOf(t, "bulletin", bulletin) != "" || strings.Count(bulletin, "Como citar") != 1 {
		t.Error("the bulletin has a second citation")
	}
}

func TestHistoryCitationSpansItsSurveys(t *testing.T) {
	t.Parallel()
	_, pages := historyPortal(t)
	path := "precos/gasolina-comum/historico/mt/index.html"
	want := "Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisas semanais de " + dateBR(trendWeeks(104)[78].SurveyStart) +
		" a 17/10/2026. Média calculada pelo Abastevo. Disponível em: " + seoSite + "/precos/gasolina-comum/historico/mt/."
	if got := citationOf(t, path, pages[path]); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestFinesAreCitedAsFines(t *testing.T) {
	t.Parallel()
	pages := portalPages(t, generateSEOPortal(t, true))
	for route, want := range map[string]*regexp.Regexp{
		"/fiscalizacao/":     regexp.MustCompile(`^Fonte: ANP, multas aplicadas, edição \S+\. Organização: Abastevo\. Disponível em: https://abastevo\.example/fiscalizacao/\.$`),
		"/en/enforcement/":   regexp.MustCompile(`^Source: ANP, fines issued\. Edition .+\. Compiled by Abastevo\. Available at: https://abastevo\.example/en/enforcement/\.$`),
		"/es/fiscalizacion/": regexp.MustCompile(`^Fuente: ANP, multas impuestas\. Edición .+\. Organizado por Abastevo\. Disponible en: https://abastevo\.example/es/fiscalizacion/\.$`),
	} {
		path := strings.TrimPrefix(route, "/") + "index.html"
		if got := citationOf(t, path, pages[path]); !want.MatchString(got) {
			t.Errorf("%s: %s", path, got)
		}
	}
	if body := pages["precos/mt/rondonopolis/index.html"]; citationOf(t, "no data", body) != "" || strings.Contains(body, guideLink) {
		t.Error("a city without a price has a citation")
	}
}

func TestGuideLinkNeedsTheLanding(t *testing.T) {
	t.Parallel()
	if !LandingRoutes["/pesquisa-com-ia/"] || LandingRoutes["/pesquisa-com-ia-2/"] {
		t.Error("the verifier does not know the guide")
	}
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: writePricePagesSnapshot(t, nil), OutputDir: out, Indexable: true, SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	for path, body := range portalPages(t, out) {
		if strings.Contains(body, "/pesquisa-com-ia/") {
			t.Errorf("%s links a guide that this host does not have", path)
		}
	}
}

// Text taken from a page must not join a trade name and a legal name.
func TestNamesStayApartAsText(t *testing.T) {
	t.Parallel()
	const legal = "Comercial Sintética de Combustíveis Ltda"
	pages := portalPages(t, generatePricePortal(t, func(stations *[]enterpriseexport.Station, _ *[]enterpriseexport.Price) {
		for i := range *stations {
			(*stations)[i].LegalName = legal
		}
	}))
	const small = `<small class="station-legal-name muted">`
	seen := 0
	for path, body := range pages {
		names := strings.Count(body, small)
		if seen += names; strings.Count(body, `<span class="search-label"> · </span>`+small) != names {
			t.Errorf("%s has a legal name without the separator", path)
		}
	}
	if seen == 0 {
		t.Fatal("no page shows a legal name")
	}
	for path, name := range map[string]string{
		"precos/mt/cuiaba/index.html": "Posto Cuiabano 1", "precos/mt/varzea-grande/index.html": "Posto Varzea 1",
		"precos/gasolina-comum/mt/cuiaba/index.html": "Posto Cuiabano 1", "en/fuel-prices/mt/cuiaba/index.html": "Posto Cuiabano 1",
	} {
		if text := htmlTag.ReplaceAllString(pages[path], ""); !strings.Contains(text, name+" · "+legal) {
			t.Errorf("%s joins the names of %s", path, name)
		}
	}
	css, err := os.ReadFile("assets/portal.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\.search-label \{ position: absolute; width: 1px;`).Match(css) {
		t.Error("the separator is not hidden on every page")
	}
}
