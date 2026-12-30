package portalgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarketLinksOnlyForMatchingPublishedDestinations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opts := Options{SnapshotDir: writeSEOFixture(t), OutputDir: filepath.Join(dir, "before"), SiteURL: seoSite, LandingURL: seoSite, Indexable: true}
	before, err := Generate(opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readPortal(t, opts.OutputDir, "precos/mt/sorriso/index.html"), "/mercado/") {
		t.Fatal("market not published yet")
	}
	if before.PriceRoutes["BR"] != "/precos/" || before.PriceRoutes["MT"] != "/precos/mt/" ||
		before.PriceRoutes["5107925"] != "/precos/mt/sorriso/" || before.PriceRoutes["5107602"] != "" {
		t.Fatalf("expected price destinations with a sample, got %v", before.PriceRoutes)
	}
	for _, route := range before.PriceRoutes {
		if _, err := os.Stat(filepath.Join(opts.OutputDir, route, "index.html")); err != nil {
			t.Fatal(err)
		}
	}
	opts.OutputDir = filepath.Join(dir, "partial")
	opts.MarketRoutes = map[string]string{"BR": "/mercado/", "MT": "/mercado/mt/", "5107925": "/mercado/mt/sorriso/"}
	partial, err := Generate(opts)
	if err != nil {
		t.Fatal(err)
	}
	if partial.ContentSHA256 == before.ContentSHA256 {
		t.Fatal("market routes not bound to artifact")
	}
	for key, route := range opts.MarketRoutes {
		body := readPortal(t, opts.OutputDir, strings.TrimPrefix(before.PriceRoutes[key], "/")+"index.html")
		if !strings.Contains(body, `href="`+route+`"`) || !strings.Contains(body, "Mercado") {
			t.Fatalf("missing %s", route)
		}
	}
	if strings.Contains(readPortal(t, opts.OutputDir, "precos/mt/cuiaba/index.html"), "/mercado/mt/cuiaba/") {
		t.Fatal("unpublished city")
	}
	if _, err := Verify(opts.OutputDir, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyLinkGraph(opts.OutputDir, LinkGraphOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	rel := "precos/mt/sorriso/index.html"
	tampered := strings.ReplaceAll(readPortal(t, opts.OutputDir, rel), "/mercado/mt/sorriso/", "/mercado/mt/cuiaba/")
	if err := os.WriteFile(filepath.Join(opts.OutputDir, rel), []byte(tampered), 0600); err != nil {
		t.Fatal(err)
	}
	refreshPortalManifest(t, opts.OutputDir)
	if _, err := Verify(opts.OutputDir, VerifyOptions{SiteURL: seoSite}); err == nil {
		t.Fatal("unchecked Market link")
	}
	opts.OutputDir = filepath.Join(dir, "rollback")
	opts.MarketRoutes = nil
	restored, err := Generate(opts)
	if err != nil || restored.ContentSHA256 != before.ContentSHA256 {
		t.Fatalf("rollback: %s %v", restored.ContentSHA256, err)
	}
}

func TestMarketRejectsInvalidRoutesAndWrongIBGE(t *testing.T) {
	t.Parallel()
	for _, routes := range []map[string]string{
		{"BR": "https://example.test/"}, {"MT": "/mercado/sp/"}, {"MT": "/mercado/mt/../sp/"}, {"ZZ": "/mercado/zz/"},
		{"5107925": "/mercado/mt/cuiaba/"}, {"5107925": "/mercado/sp/sorriso/"}, {"0000000": "/mercado/mt/sorriso/"},
		{"5107925": "/mercado/mt/sorriso/?q=x"},
	} {
		if _, err := marketDestinations(routes); err == nil {
			t.Errorf("accepted %v", routes)
		}
	}
}

func TestMarketIndexRequiresBuiltHTMLAndVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "routes.json")
	if err := WritePriceRoutes(path, map[string]string{"BR": "/mercado/"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMarketRoutes(path); err == nil {
		t.Fatal("accepted an index ahead of the HTML")
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Brasil</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	if routes, err := ReadMarketRoutes(path); err != nil || routes["BR"] != "/mercado/" {
		t.Fatalf("bad index: %v %v", routes, err)
	}
	for _, body := range []string{`{"version":2,"routes":{}}`, `{"version":1,"routes":{"BR":"/mercado/"}} {}`, `{"version":1,"routes":{"BR":"../"}}`, `{}`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadMarketRoutes(path); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestMarketIndexChangesTheGenerationAndServingKeys(t *testing.T) {
	t.Parallel()
	opts := Options{SiteURL: seoSite, LandingURL: seoSite}
	original, err := GenerationKey(opts)
	if err != nil {
		t.Fatal(err)
	}
	serving := ServingKey(opts)
	opts.MarketRoutes = map[string]string{"MT": "/mercado/mt/"}
	next, err := GenerationKey(opts)
	if err != nil {
		t.Fatal(err)
	}
	if original == next || serving == ServingKey(opts) {
		t.Fatal("cannot reuse a candidate with different Mercado dependencies")
	}
}

func TestMarketIgnoresUnknownAndCrossStatePriceDestinations(t *testing.T) {
	t.Parallel()
	g := generator{priceRoutes: map[string]string{}}
	g.exchangeRoutes("0000000", "/precos/mt/unknown/", true)
	g.exchangeRoutes("5107925", "/precos/sp/sorriso/", true)
	if len(g.priceRoutes) > 0 {
		t.Fatal("unmatched geography must stay local to the portal")
	}
}

func TestMarketPriceIndexBoundToArtifactAndVerified(t *testing.T) {
	t.Parallel()
	opts := Options{SnapshotDir: writeSEOFixture(t), OutputDir: filepath.Join(t.TempDir(), "site"), SiteURL: seoSite, LandingURL: seoSite}
	got, err := Generate(opts)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(opts.OutputDir, "precos", "market-routes.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	exported := filepath.Join(t.TempDir(), "prices.json")
	if err := WritePriceRoutes(exported, got.PriceRoutes); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(exported)
	if err != nil || string(raw) != string(want) {
		t.Fatalf("public and CLI indexes differ: %v", err)
	}
	if err := os.WriteFile(file, []byte(`{"version":1,"routes":{"5107925":"/precos/mt/cuiaba/"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	refreshPortalManifest(t, opts.OutputDir)
	if _, err := Verify(opts.OutputDir, VerifyOptions{SiteURL: seoSite}); err == nil {
		t.Fatal("accepted index for a different city")
	}
	// A previous artifact may predate public delivery of this optional index.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	refreshPortalManifest(t, opts.OutputDir)
	if _, err := Verify(opts.OutputDir, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("previous edition rejected: %v", err)
	}
}
