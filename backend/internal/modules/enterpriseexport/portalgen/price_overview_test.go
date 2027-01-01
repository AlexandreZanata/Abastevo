package portalgen

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFuelOverviewAndFleetScope(t *testing.T) {
	dir := t.TempDir()
	routes := map[string]string{"BR": "/mercado/"}
	for _, city := range ibgeTable() {
		if knownUF(city.U) {
			routes[city.U] = marketDestination(city.U)
		}
	}
	opts := Options{SnapshotDir: writePricePagesSnapshot(t, nil), OutputDir: filepath.Join(dir, "out"), SiteURL: seoSite, LandingURL: seoSite, MarketRoutes: routes, Indexable: true}
	if _, err := Generate(opts); err != nil {
		t.Fatal(err)
	}
	for _, area := range []string{"BR", "MT"} {
		route := "precos/index.html"
		if area == "MT" {
			route = "precos/mt/index.html"
		}
		html := readPortal(t, opts.OutputDir, route)
		for _, marker := range []string{`class="market-feature"`, `class="quick"`, `id="resumo"`, `href="` + routes[area] + `"`, `data-start="` + area + `"`, `id="menores"`} {
			if !strings.Contains(html, marker) {
				t.Errorf("%s missing %s", area, marker)
			}
		}
		if area == "MT" && (!strings.Contains(html, `id="cidades"`) || !strings.Contains(html, `data-uf="MT"`)) {
			t.Error("city controls missing")
		}
	}
	if _, err := Verify(opts.OutputDir, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyLinkGraph(opts.OutputDir, LinkGraphOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
}
