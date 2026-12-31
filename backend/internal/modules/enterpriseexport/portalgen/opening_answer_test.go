package portalgen

import (
	"regexp"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// firstParagraph is the first <p> after the title, with its opening tag.
var firstParagraph = regexp.MustCompile(`(?s)</h1>\s*<p([^>]*)>(.*?)</p>`)

func openingOf(t *testing.T, out, path string) (string, bool) {
	t.Helper()
	found := firstParagraph.FindStringSubmatch(readPortal(t, out, path))
	if found == nil {
		t.Fatalf("%s has no paragraph after the title", path)
	}
	return plainText(found[2]), strings.Contains(found[1], "data-answer")
}

func TestAreaPagesOpenWithDatedAnswer(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	pt, en, es := "Na pesquisa da ANP de 11/10/2026 a 17/10/2026, ", "In the ANP survey of Oct 11, 2026 to Oct 17, 2026, ", "En la encuesta de la ANP del 11/10/2026 al 17/10/2026, "
	for path, want := range map[string]string{
		"precos/index.html":                   pt + "a média da amostra no Brasil foi de R$ 6,153 por litro de gasolina comum (de R$ 5,800 a R$ 6,500 em 15 postos) e de R$ 4,320 por litro de etanol hidratado (de R$ 4,000 a R$ 4,700 em 15 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo.",
		"precos/mt/index.html":                pt + "a média da amostra no estado de Mato Grosso foi de R$ 6,230 por litro de gasolina comum (de R$ 6,000 a R$ 6,500 em 10 postos) e de R$ 4,230 por litro de etanol hidratado (de R$ 4,000 a R$ 4,500 em 10 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo.",
		"precos/mt/cuiaba/index.html":         pt + "a média da amostra em Cuiabá (MT) foi de R$ 6,250 por litro de gasolina comum (de R$ 6,000 a R$ 6,500 em 6 postos) e de R$ 4,250 por litro de etanol hidratado (de R$ 4,000 a R$ 4,500 em 6 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo.",
		"en/fuel-prices/index.html":           en + "the sample mean in Brazil was R$ 6.153 per liter of regular gasoline (R$ 5.80 to R$ 6.50 at 15 stations) and R$ 4.32 per liter of hydrous ethanol (E100) (R$ 4.00 to R$ 4.70 at 15 stations). Source: ANP. Mean calculated by Abastevo. This is not a live price.",
		"en/fuel-prices/mt/index.html":        en + "the sample mean in the state of Mato Grosso was R$ 6.23 per liter of regular gasoline (R$ 6.00 to R$ 6.50 at 10 stations) and R$ 4.23 per liter of hydrous ethanol (E100) (R$ 4.00 to R$ 4.50 at 10 stations). Source: ANP. Mean calculated by Abastevo. This is not a live price.",
		"en/fuel-prices/mt/cuiaba/index.html": en + "the sample mean in Cuiabá (MT) was R$ 6.25 per liter of regular gasoline (R$ 6.00 to R$ 6.50 at 6 stations) and R$ 4.25 per liter of hydrous ethanol (E100) (R$ 4.00 to R$ 4.50 at 6 stations). Source: ANP. Mean calculated by Abastevo. This is not a live price.",
		"es/precios/index.html":               es + "el promedio de la muestra en Brasil fue de R$ 6,153 por litro de gasolina (nafta) regular (de R$ 5,80 a R$ 6,50 en 15 estaciones) y de R$ 4,32 por litro de etanol hidratado (E100) (de R$ 4,00 a R$ 4,70 en 15 estaciones). Fuente: ANP. Promedio calculado por Abastevo. No es un precio en vivo.",
		"es/precios/mt/index.html":            es + "el promedio de la muestra en el estado de Mato Grosso fue de R$ 6,23 por litro de gasolina (nafta) regular (de R$ 6,00 a R$ 6,50 en 10 estaciones) y de R$ 4,23 por litro de etanol hidratado (E100) (de R$ 4,00 a R$ 4,50 en 10 estaciones). Fuente: ANP. Promedio calculado por Abastevo. No es un precio en vivo.",
		"es/precios/mt/cuiaba/index.html":     es + "el promedio de la muestra en Cuiabá (MT) fue de R$ 6,25 por litro de gasolina (nafta) regular (de R$ 6,00 a R$ 6,50 en 6 estaciones) y de R$ 4,25 por litro de etanol hidratado (E100) (de R$ 4,00 a R$ 4,50 en 6 estaciones). Fuente: ANP. Promedio calculado por Abastevo. No es un precio en vivo.",
		// The state and its capital have the same name and, here, the same sample.
		"precos/sp/index.html":                       pt + "a média da amostra no estado de São Paulo foi de R$ 6,000 por litro de gasolina comum (de R$ 5,800 a R$ 6,200 em 5 postos) e de R$ 4,500 por litro de etanol hidratado (de R$ 4,300 a R$ 4,700 em 5 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo.",
		"precos/sp/sao-paulo/index.html":             pt + "a média da amostra em São Paulo (SP) foi de R$ 6,000 por litro de gasolina comum (de R$ 5,800 a R$ 6,200 em 5 postos) e de R$ 4,500 por litro de etanol hidratado (de R$ 4,300 a R$ 4,700 em 5 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo.",
		"en/fuel-prices/sp/index.html":               en + "the sample mean in the state of São Paulo was R$ 6.00 per liter of regular gasoline (R$ 5.80 to R$ 6.20 at 5 stations) and R$ 4.50 per liter of hydrous ethanol (E100) (R$ 4.30 to R$ 4.70 at 5 stations). Source: ANP. Mean calculated by Abastevo. This is not a live price.",
		"es/precios/sp/index.html":                   es + "el promedio de la muestra en el estado de São Paulo fue de R$ 6,00 por litro de gasolina (nafta) regular (de R$ 5,80 a R$ 6,20 en 5 estaciones) y de R$ 4,50 por litro de etanol hidratado (E100) (de R$ 4,30 a R$ 4,70 en 5 estaciones). Fuente: ANP. Promedio calculado por Abastevo. No es un precio en vivo.",
		"precos/mt/varzea-grande/index.html":         "A pesquisa da ANP de 11/10/2026 a 17/10/2026 encontrou preço em 4 postos em Várzea Grande (MT). A média precisa de pelo menos 5 postos. Fonte: ANP. Não é preço ao vivo.",
		"en/fuel-prices/mt/varzea-grande/index.html": "The ANP survey of Oct 11, 2026 to Oct 17, 2026 found prices at 4 stations in Várzea Grande (MT). A mean needs at least 5 stations. Source: ANP. This is not a live price.",
	} {
		got, marked := openingOf(t, out, path)
		if got != want || !marked {
			t.Errorf("%s (data-answer %v)\n got %s\nwant %s", path, marked, got, want)
		}
	}
}

func TestStatesAreNamedAsStates(t *testing.T) {
	t.Parallel()
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		t.Fatal(err)
	}
	pt := map[string]string{
		"AC": "do Acre", "AL": "de Alagoas", "AM": "do Amazonas", "AP": "do Amapá", "BA": "da Bahia", "CE": "do Ceará",
		"ES": "do Espírito Santo", "GO": "de Goiás", "MA": "do Maranhão", "MG": "de Minas Gerais", "MS": "de Mato Grosso do Sul",
		"MT": "de Mato Grosso", "PA": "do Pará", "PB": "da Paraíba", "PE": "de Pernambuco", "PI": "do Piauí", "PR": "do Paraná",
		"RJ": "do Rio de Janeiro", "RN": "do Rio Grande do Norte", "RO": "de Rondônia", "RR": "de Roraima", "RS": "do Rio Grande do Sul",
		"SC": "de Santa Catarina", "SE": "de Sergipe", "SP": "de São Paulo", "TO": "do Tocantins",
	}
	if len(pt)+1 != len(ufNames) { // and the Federal District, which is not a state
		t.Fatalf("%d states of %d", len(pt), len(ufNames))
	}
	for uf, name := range pt {
		for locale, want := range map[string]string{
			"pt-BR": "no estado " + name, "en": "in the state of " + ufName(uf), "es": "en el estado de " + ufName(uf),
		} {
			if got := locales[locale].inState(uf); got != want {
				t.Errorf("%s %s = %q, want %q", locale, uf, got, want)
			}
		}
	}
	for locale, want := range map[string]string{"pt-BR": "no Distrito Federal", "en": "in Distrito Federal", "es": "en el Distrito Federal"} {
		if got := locales[locale].inState("DF"); got != want {
			t.Errorf("%s DF = %q, want %q", locale, got, want)
		}
	}
}

// On a narrow screen a line must not end between the currency and the number.
func TestOpeningAnswerKeepsThePriceTogether(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	for path, prices := range map[string]int{
		"precos/index.html": 6, "precos/mt/index.html": 6, "precos/mt/cuiaba/index.html": 6,
		"en/fuel-prices/index.html": 6, "es/precios/mt/index.html": 6,
	} {
		_, answer, _ := strings.Cut(readPortal(t, out, path), "data-answer>")
		answer, _, _ = strings.Cut(answer, "</p>")
		if got := strings.Count(answer, "R$\u00a0"); got != prices || strings.Count(answer, "R$") != prices {
			t.Errorf("%s: %d of %d prices stay together: %q", path, got, prices, answer)
		}
	}
}

// The figures of the answer are the cells of the summary table.
func TestOpeningAnswerRepeatsTheSummaryTable(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	for path, fuel := range map[string]string{
		"precos/mt/cuiaba/index.html":         "Gasolina comum",
		"en/fuel-prices/mt/cuiaba/index.html": "Regular gasoline",
		"es/precios/mt/cuiaba/index.html":     "Gasolina (nafta) regular",
	} {
		row := tableRow(readPortal(t, out, path), fuel)
		if len(row) < 7 {
			t.Fatalf("%s has no row of %s", path, fuel)
		}
		answer, _ := openingOf(t, out, path)
		for _, cell := range row[4:7] { // minimum, maximum and mean
			if !strings.Contains(answer, cell) {
				t.Errorf("%s: the answer does not have %s of the table: %s", path, cell, answer)
			}
		}
	}
	for path, period := range map[string]string{
		"precos/index.html": ppPeriod, "precos/mt/index.html": ppPeriod, "precos/mt/cuiaba/index.html": ppPeriod,
		"en/fuel-prices/mt/cuiaba/index.html": "Oct 11, 2026 to Oct 17, 2026", "es/precios/mt/index.html": "11/10/2026 al 17/10/2026",
	} {
		caption := regexp.MustCompile(`<caption>[^<]*` + regexp.QuoteMeta(period) + `[^<]*</caption>`)
		if !caption.MatchString(readPortal(t, out, path)) {
			t.Errorf("%s: no table caption with the survey period", path)
		}
	}
}

// A city with enough stations can still have too few with one fuel.
func TestOpeningAnswerWithoutAMean(t *testing.T) {
	t.Parallel()
	keep := func(fuels map[string]int) func(*[]enterpriseexport.Station, *[]enterpriseexport.Price) {
		return func(_ *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
			seen, kept := map[string]int{}, []enterpriseexport.Price{}
			for _, price := range *prices {
				key := price.RevisionID + price.FuelProduct
				if limit, ok := fuels[price.FuelProduct]; price.StationID <= ppID(6) && ok {
					if seen[key]++; seen[key] > limit {
						continue
					}
				}
				kept = append(kept, price)
			}
			*prices = kept
		}
	}
	pt := "Na pesquisa da ANP de 11/10/2026 a 17/10/2026, "
	for name, test := range map[string]struct {
		limits map[string]int
		want   string
	}{
		"one fuel below the minimum": {map[string]int{"ETHANOL": 2},
			pt + "a média da amostra em Cuiabá (MT) foi de R$ 6,250 por litro de gasolina comum (de R$ 6,000 a R$ 6,500 em 6 postos). " +
				"Com menos de 5 postos não há média: de R$ 4,000 a R$ 4,100 por litro de etanol hidratado em 2 postos. Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo."},
		"no gasoline": {map[string]int{"GASOLINE_REGULAR": 0},
			pt + "a média da amostra em Cuiabá (MT) foi de R$ 4,250 por litro de etanol hidratado (de R$ 4,000 a R$ 4,500 em 6 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo."},
		"neither, next fuel of the order": {map[string]int{"GASOLINE_REGULAR": 0, "ETHANOL": 0},
			pt + "a média da amostra em Cuiabá (MT) foi de R$ 7,000 por litro de diesel S10 (de R$ 6,800 a R$ 7,200 em 5 postos). Fonte: ANP. Média calculada pelo Abastevo. Não é preço ao vivo."},
	} {
		out := generatePricePortal(t, keep(test.limits))
		if got, _ := openingOf(t, out, "precos/mt/cuiaba/index.html"); got != test.want {
			t.Errorf("%s\n got %s\nwant %s", name, got, test.want)
		}
	}
}

func TestOpeningAnswerUnits(t *testing.T) {
	t.Parallel()
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		t.Fatal(err)
	}
	g := &generator{latest: &enterpriseexport.Revision{SurveyStart: "2026-10-11", SurveyEnd: "2026-10-17"}}
	cng := summaryRow{Code: "CNG", Unit: "M3", Stations: 2, Min: 4590, Max: 4690}
	lpg := summaryRow{Code: "LPG_P13", Unit: "KG_13", Stations: 1, Min: 130000, Max: 130000}
	flat := summaryRow{Code: "LPG_P13", Unit: "KG_13", Stations: 5, Min: 130000, Max: 130000, Mean: 130000, HasMean: true}
	for _, test := range []struct {
		locale string
		row    summaryRow
		want   string
	}{
		{"pt-BR", cng, "o preço em Natal (RN) foi de R$ 4,590 a R$ 4,690 por m³ de GNV em 2 postos."},
		{"pt-BR", lpg, "o preço em Natal (RN) foi R$ 130,000 por botijão de 13 kg de GLP em 1 posto."},
		{"pt-BR", flat, "a média da amostra em Natal (RN) foi de R$ 130,000 por botijão de 13 kg de GLP (R$ 130,000 em 5 postos)."},
		{"en", cng, "prices in Natal (RN) were R$ 4.59 to R$ 4.69 per m³ of compressed natural gas (CNG) at 2 stations."},
		{"en", lpg, "prices in Natal (RN) were R$ 130.00 per 13 kg cylinder of LPG (13 kg) at 1 station."},
		{"es", cng, "el precio en Natal (RN) fue de R$ 4,59 a R$ 4,69 por m³ de GNV (GNC) en 2 estaciones."},
	} {
		l := locales[test.locale]
		got := plainText(g.openingAnswer(l, l.text("answer.in", "place", "Natal (RN)"), []summaryRow{test.row}, 5, false))
		if !strings.Contains(got, test.want) {
			t.Errorf("%s %s\n got %s\nwant %s", test.locale, test.row.Code, got, test.want)
		}
	}
	if got := g.openingAnswer(locales["pt-BR"], "em Natal (RN)", nil, 0, false); got != "" {
		t.Errorf("an area without prices has the answer %q", got)
	}
	if got := (&generator{}).openingAnswer(locales["pt-BR"], "em Natal (RN)", []summaryRow{cng}, 5, false); got != "" {
		t.Errorf("a build without a survey has the answer %q", got)
	}
}

func TestPagesWithoutAPriceHaveNoOpeningAnswer(t *testing.T) {
	t.Parallel()
	out := generateSEOPortal(t, true)
	word := regexp.MustCompile(`(?i)\bhoje\b|mais barat|tempo real|preço atual|\btoday\b|real time|cheapest|\bhoy\b|más barat`)
	answers := 0
	for page, body := range portalPages(t, out) {
		_, answer, found := strings.Cut(body, "data-answer>")
		if !found {
			continue
		}
		answers++
		answer, _, _ = strings.Cut(answer, "</p>")
		if word.MatchString(answer) {
			t.Errorf("%s: %s", page, answer)
		}
		if strings.Count(body, "data-answer") != 1 {
			t.Errorf("%s has more than one answer", page)
		}
	}
	if answers == 0 {
		t.Fatal("no page has an answer")
	}
	for _, path := range []string{"precos/mt/rondonopolis/index.html", "en/fuel-prices/mt/rondonopolis/index.html"} {
		if strings.Contains(readPortal(t, out, path), "data-answer") {
			t.Errorf("%s has no price and has an answer", path)
		}
	}
	if !strings.Contains(readPortal(t, out, "precos/mt/rondonopolis/index.html"), "Sem preço na pesquisa ANP") {
		t.Error("the no-data notice left the page")
	}
}
