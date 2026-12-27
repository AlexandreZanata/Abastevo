package portalgen

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

func TestHeadContractOnEveryGeneratedPage(t *testing.T) {
	t.Parallel()
	out := generateSEOPortal(t, true)
	pages := portalPages(t, out)
	titles, descriptions := map[string]string{}, map[string]string{}
	indexable := 0
	for path, body := range pages {
		head := parseHead(body)
		if path == "404.html" {
			if head.Robots != "noindex,follow" || head.Canonical != "" {
				t.Errorf("404 head = %+v", head)
			}
			continue
		}
		route := "/" + strings.TrimSuffix(path, "index.html")
		if head.Canonical != seoSite+route {
			t.Errorf("%s canonical = %q, want self %q", path, head.Canonical, seoSite+route)
		}
		// Forum post pages are articles (B-BR-SEO-08); hubs stay websites.
		ogType := "website"
		for _, forum := range []string{"forum/", "en/forum/", "es/foro/"} {
			if post, ok := strings.CutPrefix(path, forum); ok && strings.Count(post, "/") == 2 {
				ogType = "article"
			}
		}
		ogLocale := "pt_BR"
		switch {
		case strings.HasPrefix(path, "en/"):
			ogLocale = "en_US"
		case strings.HasPrefix(path, "es/"):
			ogLocale = "es_419"
		}
		image := "/assets/brand/og-image-v1.png"
		if slug, ok := strings.CutPrefix(route, "/precos/"); ok {
			slug = strings.TrimSuffix(slug, "/")
			if knownUF(strings.ToUpper(slug)) || isFuelSlug(slug) {
				image = "/assets/social/precos-" + slug + ".png"
			}
		}
		for _, want := range []string{
			`<meta property="og:type" content="` + ogType + `">`, `<meta property="og:site_name" content="abastevo">`,
			`<meta property="og:locale" content="` + ogLocale + `">`, `<meta property="og:url" content="` + head.Canonical + `">`,
			`<meta property="og:image" content="` + seoSite + image + `">`,
			`<meta name="twitter:image" content="` + seoSite + image + `">`,
			`rel="preload" as="font" type="font/woff2" href="/assets/fonts/manrope-latin-wght.a30ddcd3.woff2" crossorigin`,
			`rel="preload" as="font" type="font/woff2" href="/assets/fonts/source-sans-3-latin-wght.19143dca.woff2" crossorigin`,
			`<meta name="twitter:card" content="summary_large_image">`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
		if strings.Contains(strings.ToLower(head.Title+" "+head.Description), "hoje") {
			t.Errorf("%s head says hoje", path)
		}
		if head.Robots != robotsIndexable {
			if head.Robots != "noindex,follow" {
				t.Errorf("%s robots = %q", path, head.Robots)
			}
			continue
		}
		indexable++
		if n := utf8.RuneCountInString(htmlUnescape(head.Description)); n < 120 || n > 160 {
			t.Errorf("%s description has %d characters: %q", path, n, head.Description)
		}
		if other, dup := titles[head.Title]; dup {
			t.Errorf("duplicate title %q on %s and %s", head.Title, path, other)
		}
		titles[head.Title] = path
		if other, dup := descriptions[head.Description]; dup {
			t.Errorf("duplicate description on %s and %s", path, other)
		}
		descriptions[head.Description] = path
	}
	if indexable < 20 {
		t.Fatalf("only %d indexable pages in the SEO fixture", indexable)
	}
	city := parseHead(pages["precos/mt/cuiaba/index.html"])
	if city.Title != "Preços dos combustíveis e postos em Cuiabá (MT) – ANP 17/10/2026" {
		t.Errorf("city title = %q", city.Title)
	}
	if !strings.Contains(city.Description, "R$ 6,099 a R$ 6,399") || !strings.Contains(city.Description, "11/10 a 17/10/2026") {
		t.Errorf("city description lacks real figures: %q", city.Description)
	}
	if state := parseHead(pages["precos/mt/index.html"]); state.Title != "Preço dos combustíveis em Mato Grosso por cidade – ANP 17/10/2026" {
		t.Errorf("state title = %q", state.Title)
	}
	station := pages["postos/"+seoID(1)+"/index.html"]
	if head := parseHead(station); head.Title != "Auto Posto Cuiabá Ltda – preços em Cuiabá (MT)" || head.Robots != robotsIndexable ||
		!strings.Contains(head.Description, "pesquisa ANP de 11/10 a 17/10/2026") || !strings.Contains(head.Description, "Gasolina comum R$ 6,199") {
		t.Errorf("station head = %+v", head)
	}
	if !strings.Contains(station, `<h1>Auto Posto Cuiabá Ltda <span class="h1-place">– Cuiabá (MT)</span></h1>`) || !strings.Contains(station, "Nome no cadastro da ANP: AUTO POSTO CUIABÁ LTDA") {
		t.Error("station H1 is not title case, lacks its place label or hides the registry name")
	}
	cityPage := pages["precos/mt/cuiaba/index.html"]
	if !strings.Contains(cityPage, "<h1>Preços de combustíveis em Cuiabá (MT)</h1>") {
		t.Error("city H1 is not descriptive")
	}
	shellA := parseHead(pages["postos/"+seoID(2)+"/index.html"]).Title
	shellB := parseHead(pages["postos/"+seoID(3)+"/index.html"]).Title
	if shellA == shellB || !strings.Contains(shellA, "Rua A") || !strings.Contains(shellB, "Rua B") {
		t.Errorf("duplicate station names not disambiguated: %q / %q", shellA, shellB)
	}
	for id, why := range map[string]string{seoID(6): "stale price", seoID(7): "no street", seoID(18): "no price"} {
		if head := parseHead(pages["postos/"+id+"/index.html"]); head.Robots != "noindex,follow" {
			t.Errorf("station with %s is %q", why, head.Robots)
		}
	}
	if head := parseHead(pages["postos/"+seoID(12)+"/index.html"]); head.Robots != robotsIndexable {
		t.Errorf("station inside the 8-week window is %q", head.Robots)
	}
	if head := parseHead(pages["fiscalizacao/index.html"]); head.Robots != robotsIndexable {
		t.Errorf("fiscalização hub = %+v", head)
	}
}

func TestPreviewBuildIsHiddenEverywhere(t *testing.T) {
	t.Parallel()
	out := generateSEOPortal(t, false)
	for path, body := range portalPages(t, out) {
		if head := parseHead(body); head.Robots != "noindex,nofollow" {
			t.Errorf("%s robots = %q in a non-indexable build", path, head.Robots)
		}
	}
	if _, err := Verify(out, VerifyOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readPortal(t, out, "robots.txt"), "Allow: /") {
		t.Error("preview robots allows crawling")
	}
}

func TestHeadEscapesHostileStationNames(t *testing.T) {
	t.Parallel()
	snapshot := writeFixtureWithNames(t, `POSTO "X" <B>&</B>`)
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Indexable: true, SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	body := readPortal(t, out, "postos/"+stA+"/index.html")
	if strings.Contains(body, "<B>&</B>") || strings.Contains(body, "<b>&</b>") || !strings.Contains(parseHead(body).Title, "Posto &#34;X&#34; &lt;") {
		t.Errorf("hostile name not escaped in head: %s", parseHead(body).Title)
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
}

func writeFixtureWithNames(t *testing.T, name string) string {
	t.Helper()
	return writeFixtureWith(t, func(stations *[]enterpriseexport.Station, _ *[]enterpriseexport.Price) {
		(*stations)[0].DisplayName = name
	})
}

func htmlUnescape(value string) string {
	return strings.NewReplacer("&#34;", `"`, "&#39;", "'", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(value)
}

func TestStationSearchResultsRetainLanguageAndDistinguishingFacts(t *testing.T) {
	t.Parallel()
	name := "POSTO MONUMENTO COMERCIO DE COMBUSTIVEIS E SERVICOS RODOVIARIOS LTDA"
	snapshot := writeFixtureWithNames(t, name)
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Indexable: true, SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	for route, text := range map[string]string{"en/stations/": "fuel prices in", "es/estaciones/": "precios en"} {
		head := parseHead(readPortal(t, out, route+stA+"/index.html"))
		if !strings.Contains(head.Title, text) || !strings.Contains(head.Title, "Posto") || utf8.RuneCountInString(head.Title) > titleMax {
			t.Errorf("Lost localized meaning in %q", head.Title)
		}
	}
	e := stationEntry{name: name, city: "Campina Grande", station: enterpriseexport.Station{State: "PB"}}
	e.facts.LastObserved = "2026-11-24"
	for _, extra := range []string{"Identificador 00000001.", "Identificador 00000002."} {
		s := (&generator{}).stationDescription(e, nil, extra)
		if !strings.Contains(s, extra) || utf8.RuneCountInString(s) > descriptionMax || !strings.Contains(s, "24/11/2026") {
			t.Errorf("Lost distinguishing reference or survey date in %q", s)
		}
	}
}
