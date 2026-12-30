package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

func TestRefreshMarketUsesOnlyTheServingLanding(t *testing.T) {
	root, portal, handler, script := refreshFixture(t)
	handler.LandingURL = handler.SiteURL
	writeRefreshExport(t, root, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	// Emulate a pre-Mercado landing and rollback target.
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	before := refreshCurrent(t, portal)
	market := filepath.Join(filepath.Dir(script), "mercado")
	city := filepath.Join(market, "sp", "sao-paulo")
	if err := os.MkdirAll(city, 0700); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(market, "routes.json")
	const route = "/mercado/sp/sao-paulo/"
	if err := portalgen.WritePriceRoutes(index, map[string]string{"3550308": route}); err != nil {
		t.Fatal(err)
	}
	if err := runRefresh(t, handler); err == nil || refreshCurrent(t, portal).ContentSHA256 != before.ContentSHA256 {
		t.Fatal("index ahead of actual HTML changed serving data")
	}
	if err := os.WriteFile(filepath.Join(city, "index.html"), []byte("<h1>SP</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	published := refreshCurrent(t, portal)
	body, err := os.ReadFile(filepath.Join(portal, "current", "precos", "sp", "sao-paulo", "index.html"))
	if err != nil || !strings.Contains(string(body), `href="`+route+`"`) || published.ContentSHA256 == before.ContentSHA256 {
		t.Fatalf("published landing not linked: %v", err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := runRefresh(t, handler); err != nil || refreshCurrent(t, portal).ContentSHA256 != before.ContentSHA256 {
		t.Fatalf("rollback did not remove links: %v", err)
	}
}

func TestRefreshRefusesMarketSwitchDuringGeneration(t *testing.T) {
	root, portal, handler, script := refreshFixture(t)
	handler.LandingURL = handler.SiteURL
	writeRefreshExport(t, root, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	market := filepath.Join(filepath.Dir(script), "mercado")
	if err := os.Mkdir(market, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(market, "index.html"), []byte("<h1>BR</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(market, "routes.json")
	if err := portalgen.WritePriceRoutes(index, map[string]string{"BR": "/mercado/"}); err != nil {
		t.Fatal(err)
	}
	handler.Generate = func(opts portalgen.Options) (portalgen.Result, error) {
		result, err := portalgen.Generate(opts)
		if err != nil {
			t.Fatal(err)
		}
		return result, os.Remove(index)
	}
	if err := runRefresh(t, handler); err == nil {
		t.Fatal("accepted a removed destination")
	}
	if _, err := os.Lstat(filepath.Join(portal, "current")); !os.IsNotExist(err) {
		t.Fatal("serving pointer changed")
	}
}
