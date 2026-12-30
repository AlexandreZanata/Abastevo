package main

import (
	"os"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// The answer sends its reader to the page that the portal writes for the city,
// so both take the address from the same function (B-BR-SEO-03).
func TestFuelAnswerCityIsAPageOfThePortal(t *testing.T) {
	for _, c := range [][4]string{
		{"5107925", "MT", "Sorriso", "/precos/mt/sorriso/"},
		{"3550308", "SP", "São Paulo", "/precos/sp/sao-paulo/"},
		{"1100015", "RO", "Alta Floresta d'Oeste", "/precos/ro/alta-floresta-doeste/"},
		{"5300108", "DF", "Brasília", "/precos/df/brasilia/"},
	} {
		if name, page := answerCity(c[0], c[1]); name != c[2] || page != c[3] {
			t.Errorf("%s = %q %q, want %q %q", c[0], name, page, c[2], c[3])
		}
	}
	for _, c := range [][2]string{{"", ""}, {"9999999", "MT"}, {"5107925", "SP"}, {"5107925", ""}} {
		if name, page := answerCity(c[0], c[1]); name != "" || page != "" {
			t.Errorf("%v = %q %q, want nothing", c, name, page)
		}
	}
}

// Every city of the survey has the address of the portal and the shared slug
// (contracts/testdata/share-links/slug-v1.psv, which the apps follow too).
func TestFuelAnswerCitySlugsFollowTheSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/testdata/share-links/slug-v1.psv")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for line := range strings.Lines(string(raw)) {
		name, slug, ok := strings.Cut(strings.TrimSpace(line), "|")
		if !ok || strings.HasPrefix(line, "#") || slug == "" {
			continue
		}
		for _, uf := range []string{"SP", "MT", "RO", "RS", "PR", "PB", "CE"} {
			code, found := municipalities.Code(uf, name)
			if !found {
				continue
			}
			checked++
			_, page := answerCity(code, uf)
			_, fuelPage := portalgen.GasolineCity(code, uf)
			if want := "/precos/" + strings.ToLower(uf) + "/" + slug + "/"; page != want || fuelPage != "/precos/gasolina-comum"+strings.TrimPrefix(want, "/precos") {
				t.Errorf("%s/%s = %q beside %q, want %q", uf, name, page, fuelPage, want)
			}
		}
	}
	if checked < 8 {
		t.Fatalf("only %d vectors name a city", checked)
	}
}
