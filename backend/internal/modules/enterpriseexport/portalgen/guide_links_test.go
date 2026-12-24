package portalgen

import (
	"strings"
	"testing"
)

// B-BR-SEO-68: the price pages link the guides of the fuels they show.

const guideRoot = `href="/guias/`

func missingGuides(body string, slugs ...string) (missing []string) {
	for _, slug := range slugs {
		if !strings.Contains(body, guideRoot+slug+`/"`) {
			missing = append(missing, slug)
		}
	}
	return missing
}

func TestFuelFamilyGuideRoutes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		codes []string
		want  string
	}{
		"regular": {[]string{"GASOLINE_REGULAR"}, "gasolina-comum-ou-aditivada,como-e-formado-o-preco-da-gasolina,etanol-ou-gasolina,icms-sobre-combustiveis,precos-diferentes-entre-cidades"},
		"podium":  {[]string{"GASOLINE_PREMIUM_GRADE"}, "como-e-formado-o-preco-da-gasolina,icms-sobre-combustiveis,precos-diferentes-entre-cidades"},
		"ethanol": {[]string{"ETHANOL"}, "etanol-ou-gasolina,icms-sobre-combustiveis,precos-diferentes-entre-cidades"},
		"diesel":  {[]string{"DIESEL_S500"}, "diesel-s10-ou-s500,icms-sobre-combustiveis,precos-diferentes-entre-cidades"},
		"cng":     {[]string{"CNG"}, "gnv-compensa,precos-diferentes-entre-cidades"},
		"lpg":     {[]string{"LPG_P13"}, "precos-diferentes-entre-cidades"},
	} {
		got := []string{}
		for _, route := range fuelGuideRoutes(tc.codes) {
			if !LandingRoutes[route] || landingGuideLabels[route] == "" || localizedEditorialPaths[route][0] == "" {
				t.Errorf("%s: %s is not a known labelled guide", name, route)
			}
			got = append(got, strings.Trim(strings.TrimPrefix(route, "/guias/"), "/"))
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%s = %s, want %s", name, strings.Join(got, ","), tc.want)
		}
	}
}

func TestPricePagesLinkTheGuidesOfTheirFuels(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	pages := portalPages(t, out)
	for path, slugs := range map[string][]string{
		"precos/diesel-s10/index.html":           {"diesel-s10-ou-s500", "icms-sobre-combustiveis", "precos-diferentes-entre-cidades"},
		"precos/diesel-s10/mt/index.html":        {"diesel-s10-ou-s500", "precos-diferentes-entre-cidades"},
		"precos/diesel-s10/mt/cuiaba/index.html": {"diesel-s10-ou-s500"},
		"precos/gasolina-comum/index.html":       {"gasolina-comum-ou-aditivada", "como-e-formado-o-preco-da-gasolina", "etanol-ou-gasolina"},
		"precos/etanol/mt/index.html":            {"etanol-ou-gasolina", "icms-sobre-combustiveis"},
		"precos/mt/cuiaba/index.html":            {"diesel-s10-ou-s500", "gnv-compensa", "gasolina-comum-ou-aditivada", "precos-diferentes-entre-cidades"},
		"precos/mt/index.html":                   {"diesel-s10-ou-s500", "precos-diferentes-entre-cidades"},
	} {
		body, ok := pages[path]
		if !ok {
			t.Errorf("no page %s", path)
			continue
		}
		if missing := missingGuides(body, slugs...); len(missing) > 0 {
			t.Errorf("%s does not link %v", path, missing)
		}
		for _, slug := range slugs {
			if strings.Count(body, guideRoot+slug+`/"`) > 1 {
				t.Errorf("%s links %s twice", path, slug)
			}
		}
	}
	if missing := missingGuides(pages["precos/diesel-s10/index.html"], "gnv-compensa", "gasolina-comum-ou-aditivada"); len(missing) != 2 {
		t.Error("the diesel page links guides of other fuels")
	}
	for path, want := range map[string]string{
		"en/fuel-prices/diesel-s10/mt/index.html": `href="/en/guides/diesel-s10-or-s500/">Diesel S10 or S500 in Brazil`,
		"es/precios/mt/cuiaba/index.html":         `href="/es/guias/conviene-el-gnv/">¿Conviene instalar GNV en Brasil?`,
	} {
		if !strings.Contains(pages[path], want) {
			t.Errorf("%s lacks %s", path, want)
		}
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("link graph: %v", err)
	}
}
