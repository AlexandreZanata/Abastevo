package domain

import (
	"strings"
	"testing"
)

func sample() City {
	return City{ID: "5103403", Name: "Cuiabá", UF: "MT", URL: "https://abastevo.com.br/precos/gasolina-comum/mt/cuiaba/", Start: "2026-12-13", End: "2026-12-19", Count: 19, Min: 6590, Max: 6990, Revision: "edition"}
}
func TestEditionDistinguishesTwoPurchasesAndCarriesSource(t *testing.T) {
	c := sample()
	e, err := Create(c, "Rádio A & B", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{e.Article, e.Caption, e.Radio} {
		for _, token := range []string{"Cuiabá", "ANP", "Abastevo", "19 postos", "2026", "50 litros"} {
			if !strings.Contains(s, token) {
				t.Errorf("%q missing %q", s, token)
			}
		}
	}
	for _, s := range []string{e.Article, e.Caption} {
		for _, token := range []string{"R$ 329,50", "R$ 349,50", "R$ 20,00", c.URL, "www.gov.br/anp"} {
			if !strings.Contains(s, token) {
				t.Errorf("missing %q", token)
			}
		}
	}
	if strings.Contains(e.Radio, "https:") || !strings.Contains(e.Radio, "20 reais") {
		t.Fatal(e.Radio)
	}
}
func TestEditionMilliPrecisionNoFalseSaving(t *testing.T) {
	c := sample()
	c.Min = 6591
	c.Max = 6592
	e, err := Create(c, "Jornal", 15)
	if err != nil || !strings.Contains(e.Article, "6,591") || !strings.Contains(e.Article, "R$ 0,02") {
		t.Fatalf("%+v %v", e, err)
	}
	c.Max = c.Min
	e, err = Create(c, "Jornal", 15)
	if err != nil || !strings.Contains(e.Article, "mesmo preço") || strings.Contains(e.Article, "economia") {
		t.Fatalf("%+v %v", e, err)
	}
}
func TestEditionRejectsInvalidClaim(t *testing.T) {
	for _, name := range []string{"A", " A", "A  B", "A\nB", "<a>", "--", strings.Repeat("ç", 41)} {
		if ValidBrand(name) {
			t.Error(name)
		}
	}
	for _, l := range []int{-1, 0, 9, 101} {
		if _, err := Create(sample(), "Marca", l); err == nil {
			t.Error(l)
		}
	}
	for _, change := range []func(*City){func(c *City) { c.Count = 4 }, func(c *City) { c.Min = c.Max + 1 }, func(c *City) { c.Max = 1 << 62 }, func(c *City) { c.Start = "2026-12-01" }, func(c *City) { c.End = "bad" }, func(c *City) { c.ID = "not a city" }} {
		c := sample()
		change(&c)
		if _, err := Create(c, "Marca", 50); err == nil {
			t.Fatal(c)
		}
	}
}
