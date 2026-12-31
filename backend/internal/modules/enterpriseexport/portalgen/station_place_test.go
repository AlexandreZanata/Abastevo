package portalgen

import (
	"regexp"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// A reader and an assistant know "Cuiabá (MT)", not 5103403/MT.
func TestStationTablesNameTheCity(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	code := regexp.MustCompile(`\b\d{7}/[A-Z]{2}\b`)
	tables := regexp.MustCompile(`(?s)<table.*?</table>`)
	for _, path := range []string{
		"precos/mt/cuiaba/index.html", "precos/mt/varzea-grande/index.html", "precos/gasolina-comum/mt/index.html",
		"en/fuel-prices/mt/cuiaba/index.html", "en/fuel-prices/regular-gasoline/mt/index.html",
		"es/precios/mt/cuiaba/index.html", "es/precios/gasolina-comun/mt/index.html",
	} {
		body := strings.Join(tables.FindAllString(readPortal(t, out, path), -1), "\n")
		if found := code.FindString(body); found != "" {
			t.Errorf("%s prints the code %s in a table", path, found)
		}
		// Below five stations a city has a list and no ranking.
		if !strings.Contains(path, "varzea") && !strings.Contains(body, ">Cuiabá (MT)</td>") {
			t.Errorf("%s does not name the city of a station", path)
		}
	}
}

func TestStationPlaceNeverShowsACode(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		station enterpriseexport.Station
		want    string
	}{
		"city of the IBGE table": {enterpriseexport.Station{MunicipalityCode: "5107925", State: "MT"}, "Sorriso (MT)"},
		"name of the address":    {enterpriseexport.Station{MunicipalityCode: "9999999", State: "MT", Address: map[string]string{"municipio": "CIDADE NOVA"}}, "Cidade Nova (MT)"},
		"unknown city":           {enterpriseexport.Station{MunicipalityCode: "9999999", State: "MT", Address: map[string]string{"municipio": "9999999"}}, "Mato Grosso"},
		"no city":                {enterpriseexport.Station{State: "MT"}, "Mato Grosso"},
		"no place":               {enterpriseexport.Station{MunicipalityCode: "5107925"}, "Sorriso"},
		"nothing":                {enterpriseexport.Station{}, ""},
	} {
		if got := stationPlace(test.station); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}
