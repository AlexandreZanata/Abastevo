package portalgen

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const sharedHeaderContract = "../../../../../contracts/i18n/site-header.json"

var (
	headerLink  = regexp.MustCompile(`<a href="([^"]+)"(?: aria-current="([^"]+)")?>([^<]+?)(?: <small>\(([^<]+)\)</small>)?</a>`)
	sharedCrumb = regexp.MustCompile(`^<nav class="site-crumb" aria-label="[^"]+">(?:<a href="[^"]+">[^<]+</a> / )+<strong aria-current="page">[^<]+</strong></nav>$`)
	anyCrumb    = regexp.MustCompile(`<nav class="[^"]*crumb[^"]*"[^>]*>.*?</nav>`)
)

type contractEntry struct{ ID, Label, Href, Note string }

func readHeaderContract(t *testing.T) map[string][]contractEntry {
	t.Helper()
	raw, err := os.ReadFile(filepath.FromSlash(sharedHeaderContract))
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := localizationAssets.ReadFile(headerContractPath)
	if err != nil || string(embedded) != string(raw) {
		t.Fatalf("the embedded header contract is stale, run go generate ./internal/modules/enterpriseexport/portalgen: %v", err)
	}
	var contract struct{ Locales map[string][]contractEntry }
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	return contract.Locales
}

func headerNav(t *testing.T, path, body, class string) [][]string {
	t.Helper()
	header, _, _ := strings.Cut(body, "</header>")
	_, markup, found := strings.Cut(header, `<nav class="`+class+`"`)
	if !found {
		t.Fatalf("%s has no %s", path, class)
	}
	nav, _, _ := strings.Cut(markup, "</nav>")
	return headerLink.FindAllStringSubmatch(html.UnescapeString(nav), -1)
}

func pageLocale(path string) string {
	for _, locale := range []string{"en", "es"} {
		if strings.HasPrefix(path, locale+"/") {
			return locale
		}
	}
	return defaultPortalLocale
}

// B-BR-SEO-76: the price portal once lost "IA" and "API". Every page of every
// language must list the whole site header, in its order, and mark the entry
// the reader is in.
func TestEveryPageFollowsTheSiteHeaderContract(t *testing.T) {
	t.Parallel()
	contract := readHeaderContract(t)
	marked := map[string]int{}
	for path, body := range portalPages(t, generateSEOPortal(t, true)) {
		if !strings.Contains(body, `<header class="topbar">`) {
			continue // Redirect stubs have no page frame.
		}
		locale := pageLocale(path)
		route := "/" + strings.TrimSuffix(path, "index.html")
		links := headerNav(t, path, body, "topnav")
		if len(links) != len(contract[locale]) {
			t.Fatalf("%s header has %d entries, the contract has %d", path, len(links), len(contract[locale]))
		}
		menu := map[string]bool{}
		for _, link := range headerNav(t, path, body, "site-nav") {
			menu[link[1]] = true
		}
		for i, want := range contract[locale] {
			got := contractEntry{ID: want.ID, Label: links[i][3], Href: links[i][1], Note: links[i][4]}
			if got != want {
				t.Errorf("%s header entry %d = %+v, want %+v", path, i, got, want)
			}
			if !menu[want.Href] {
				t.Errorf("%s menu lost %s", path, want.Label)
			}
			mark := ""
			if want.ID == "prices" && strings.HasPrefix(route, want.Href) {
				mark = "true"
				if route == want.Href {
					mark = "page"
				}
				marked[locale+" "+mark]++
			}
			if links[i][2] != mark {
				t.Errorf("%s header entry %s has aria-current %q, want %q", path, want.Label, links[i][2], mark)
			}
		}
	}
	for _, want := range []string{"pt-BR page", "pt-BR true", "en page", "en true", "es page", "es true"} {
		if marked[want] == 0 {
			t.Errorf("no page checked the current entry: %s", want)
		}
	}
}

// B-BR-SEO-77: one breadcrumb for the whole site, always visible.
func TestEveryPageDrawsTheSharedBreadcrumb(t *testing.T) {
	t.Parallel()
	seen := 0
	for path, body := range portalPages(t, generateSEOPortal(t, true)) {
		crumbs := anyCrumb.FindAllString(body, -1)
		if len(crumbs) == 0 {
			if strings.Contains(body, `"BreadcrumbList"`) {
				t.Errorf("%s declares a breadcrumb and does not show it", path)
			}
			continue
		}
		seen++
		if len(crumbs) != 1 || !sharedCrumb.MatchString(crumbs[0]) {
			t.Errorf("%s does not use the shared breadcrumb: %q", path, crumbs)
		}
	}
	if seen < 25 {
		t.Fatalf("only %d pages have a breadcrumb", seen)
	}
	css, err := embeddedAssets.ReadFile("assets/portal.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range strings.Split(string(css), "}") {
		selector, body, _ := strings.Cut(rule, "{")
		if strings.Contains(selector, "crumb") && (strings.Contains(body, "clip") || strings.Contains(body, "display: none")) {
			t.Errorf("a rule hides the breadcrumb: %s", strings.TrimSpace(rule))
		}
	}
}

// Without the public site the header keeps to the portal's own pages (B-BR-SEO-65).
func TestStandaloneHeaderHasNoSiteEntries(t *testing.T) {
	t.Parallel()
	g := &generator{}
	var err error
	if g.header, err = loadHeaderContract(); err != nil {
		t.Fatal(err)
	}
	links := g.portugueseNavigation("/metodologia/")
	if len(links) != 2 || links[0].Href != "/precos/" || links[1].Current != "page" {
		t.Errorf("standalone header = %+v", links)
	}
	g.opts.OfficialOnly = true
	if links = g.portugueseNavigation("/fiscalizacao/registro/1/"); links[0].Label != "Fiscalização" || links[0].Current != "true" {
		t.Errorf("official header = %+v", links)
	}
	g.opts = Options{LandingURL: "https://site.example"}
	g.landingPrefix = "https://site.example"
	links = g.siteNavigation(defaultPortalLocale, "/precos/")
	if links[0].Href != "/precos/" || links[1].Href != "https://site.example/#aplicativo" || !strings.HasPrefix(links[len(links)-1].Href, "https://developers.") {
		t.Errorf("header of a portal on another origin = %+v", links)
	}
}
