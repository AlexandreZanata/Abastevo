package portalgen

import (
	"html"
	"strings"
	"testing"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// B-BR-HIST-16: the series compares means of a sample that changes, and every
// place that shows a difference says so.

func TestHistorySaysThatTheSurveyedStationsChange(t *testing.T) {
	t.Parallel()
	all := weekRange(0, 59)
	_, pages := generateTrendPortal(t, 60,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "L", trendPoints(5000, all...)),
	)
	for path, want := range map[string]string{
		"precos/gasolina-comum/index.html":           "não é a variação de preço dos mesmos postos",
		"en/fuel-prices/regular-gasoline/index.html": "not the price change of the same stations",
		"es/precios/gasolina-comun/index.html":       "no es la variación de precio de las mismas estaciones",
		historyBrazilPage:                            "não é a variação de preço dos mesmos postos",
		"metodologia/index.html":                     "Histórico de preços",
		"en/methodology/index.html":                  "Price history",
		"es/metodologia/index.html":                  "Historial de precios",
	} {
		body, ok := pages[path]
		if !ok {
			t.Fatalf("page %s was not generated", path)
		}
		if !strings.Contains(html.UnescapeString(plainText(body)), want) {
			t.Errorf("%s misses %q", path, want)
		}
	}
	if caption := pages[historyBrazilPage]; !strings.Contains(html.UnescapeString(caption[strings.Index(caption, "<caption>"):strings.Index(caption, "</caption>")]), "mesmos postos") {
		t.Error("the table of changes does not warn about the sample")
	}
	_, without := generateTrendPortal(t, 0)
	for _, path := range []string{"metodologia/index.html", "en/methodology/index.html", "es/metodologia/index.html"} {
		text := html.UnescapeString(plainText(without[path]))
		for _, unwanted := range []string{"Histórico de preços", "Price history", "Historial de precios"} {
			if strings.Contains(text, unwanted) {
				t.Errorf("%s describes a series that the build does not have: %s", path, unwanted)
			}
		}
	}
}
