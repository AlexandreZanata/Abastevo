package portalgen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultMinInboundLinks is the B-BR-SEO-07 target of body links from
// distinct pages into every indexable page.
const DefaultMinInboundLinks = 3

type LinkGraphOptions struct {
	SiteURL    string
	MinInbound int
}

type LinkGraphResult struct {
	Pages       int
	Indexable   int
	SitemapURLs int
	// MinInbound is the smallest inbound body-link count per page family
	// among indexable pages.
	MinInbound map[string]int
	// StationsBelowTarget counts indexable stations held to the min(target,
	// n) city bound because their city has fewer than target indexable
	// stations.
	StationsBelowTarget int
	// Digest binds the sorted link graph; identical builds have identical
	// digests.
	Digest string
}

var (
	anchorTag      = regexp.MustCompile(`(?s)<a\b[^>]*\bhref="([^"]*)"[^>]*>(.*?)</a>`)
	anyHref        = regexp.MustCompile(`\bhref="([^"]*)"`)
	tagPattern     = regexp.MustCompile(`<[^>]+>`)
	cityRoutePath  = regexp.MustCompile(`^/precos/[a-z]{2}/[a-z0-9-]+/$`)
	genericAnchors = map[string]bool{
		"clique aqui": true, "aqui": true, "saiba mais": true, "leia mais": true, "veja mais": true, "link": true, "mais": true, "acesse": true,
		"click here": true, "here": true, "learn more": true, "read more": true, "more": true,
		"haz clic aquí": true, "haga clic aquí": true, "aquí": true, "más información": true, "leer más": true, "más": true,
	}
	mainOpenMarker  = []byte(`<main id="conteudo"`)
	mainCloseMarker = []byte(`</main>`)
)

type graphPage struct {
	locale     string
	robots     string
	canonical  string
	contextual map[string]bool
}

// VerifyLinkGraph checks the internal link graph of one generated portal
// (B-BR-SEO-07): every sitemap URL is an indexable, self-canonical page and
// every indexable page is in the sitemap; no root-relative link targets a
// missing route (landing routes are the LandingRoutes allowlist); no body
// anchor is generic; every indexable page has at least MinInbound body links
// from distinct pages in its own language, except stations, held to
// min(MinInbound, n), where n is the number of available sources in the
// language: the other indexable stations and the city when it is translated.
func VerifyLinkGraph(dir string, opts LinkGraphOptions) (LinkGraphResult, error) {
	minInbound := opts.MinInbound
	if minInbound <= 0 {
		minInbound = DefaultMinInboundLinks
	}
	files, err := walkArtifact(context.Background(), dir)
	if err != nil {
		return LinkGraphResult{}, err
	}
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		return LinkGraphResult{}, err
	}
	manifest, err := readPortalManifest(dir)
	if err != nil {
		return LinkGraphResult{}, err
	}
	market, err := marketDestinations(manifest.MarketRoutes)
	if err != nil {
		return LinkGraphResult{}, err
	}
	exists := map[string]bool{}
	for _, file := range files {
		rel := file.path
		exists[rel] = true
	}
	pages := map[string]*graphPage{}
	languagePages := map[string]portalLanguagePage{}
	for _, file := range files {
		rel := file.path
		if !strings.HasSuffix(rel, "index.html") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return LinkGraphResult{}, err
		}
		route := "/" + strings.TrimSuffix(rel, "index.html")
		page := &graphPage{contextual: map[string]bool{}}
		if match := metaRobots.FindSubmatch(body); match != nil {
			page.robots = string(match[1])
		}
		if match := canonicalLink.FindSubmatch(body); match != nil {
			page.canonical = string(match[1])
		}
		languagePage, err := collectPortalLanguagePage(route, page.canonical, page.robots == robotsIndexable, body, locales)
		if err != nil {
			return LinkGraphResult{}, err
		}
		page.locale = languagePage.locale.Code
		if languagePage.identity != "" || len(languagePage.alternates) > 0 {
			languagePages[route] = languagePage
		}
		for _, match := range anyHref.FindAllSubmatch(body, -1) {
			if target, internal := internalTarget(string(match[1])); internal && !targetExists(target, exists) && market[rel] != target {
				return LinkGraphResult{}, fmt.Errorf("linkgraph: %s links missing route %s", route, target)
			}
		}
		main := mainContent(body)
		for _, match := range anchorTag.FindAllSubmatch(main, -1) {
			text := strings.ToLower(strings.TrimSpace(html.UnescapeString(string(tagPattern.ReplaceAll(match[2], nil)))))
			if genericAnchors[text] {
				return LinkGraphResult{}, fmt.Errorf("linkgraph: generic anchor %q on %s", text, route)
			}
			if target, internal := internalTarget(string(match[1])); internal && target != route && strings.HasSuffix(target, "/") {
				page.contextual[target] = true
			}
		}
		pages[route] = page
	}
	site := strings.TrimRight(opts.SiteURL, "/")
	if err := checkPortalLanguagePages(languagePages, site); err != nil {
		return LinkGraphResult{}, err
	}
	result := LinkGraphResult{Pages: len(pages), MinInbound: map[string]int{}}
	indexable := map[string]bool{}
	for route, page := range pages {
		if page.robots != robotsIndexable {
			continue
		}
		indexable[route] = true
		if site != "" && page.canonical != site+route {
			return LinkGraphResult{}, fmt.Errorf("linkgraph: %s is not self-canonical", route)
		}
	}
	result.Indexable = len(indexable)
	listed, err := sitemapRoutes(dir, exists, locales)
	if err != nil {
		return LinkGraphResult{}, err
	}
	result.SitemapURLs = len(listed)
	for route, loc := range listed {
		page, ok := pages[route]
		if !ok || !indexable[route] || page.canonical != loc {
			return LinkGraphResult{}, fmt.Errorf("linkgraph: sitemap URL %s is not an indexable self-canonical page", loc)
		}
	}
	for route := range indexable {
		if _, ok := listed[route]; !ok {
			return LinkGraphResult{}, fmt.Errorf("linkgraph: indexable %s is absent from the sitemap", route)
		}
	}
	inbound := map[string]int{}
	cityStations := map[string]int{}
	stationCity := map[string]string{}
	cityInLocale := map[string]bool{}
	for route, page := range pages {
		for target := range page.contextual {
			if resolved := pages[target]; resolved != nil && resolved.locale == page.locale {
				inbound[target]++
			}
		}
		if indexable[route] && strings.HasPrefix(languagePages[route].identity, "/postos/") {
			for _, target := range sortedKeys(page.contextual) {
				identity := languagePages[target].identity
				if cityRoutePath.MatchString(identity) {
					key := page.locale + "\x00" + identity
					stationCity[route] = key
					cityStations[key]++
					cityInLocale[key] = cityInLocale[key] || languagePages[target].locale.Code == page.locale
					break
				}
			}
		}
	}
	var violations []string
	for _, route := range sortedKeys(indexable) {
		required, family := minInbound, routeFamily(route)
		if localized, ok := languagePages[route]; ok && localized.locale.Code != defaultPortalLocale {
			family = localized.locale.Code + ":" + routeFamily(localized.identity)
		}
		if strings.HasPrefix(languagePages[route].identity, "/postos/") {
			key := stationCity[route]
			n := 1
			if key != "" {
				n = cityStations[key] - 1
				if cityInLocale[key] {
					n++
				}
			}
			if n < minInbound {
				required = n
				result.StationsBelowTarget++
			}
		}
		if inbound[route] < required {
			violations = append(violations, fmt.Sprintf("%s has %d inbound body links, needs %d", route, inbound[route], required))
		}
		if current, ok := result.MinInbound[family]; !ok || inbound[route] < current {
			result.MinInbound[family] = inbound[route]
		}
	}
	if len(violations) > 0 {
		if len(violations) > 5 {
			violations = append(violations[:5], fmt.Sprintf("and %d more", len(violations)-5))
		}
		return LinkGraphResult{}, fmt.Errorf("linkgraph: %s", strings.Join(violations, "; "))
	}
	hash := sha256.New()
	for _, route := range sortedKeys(pages) {
		fmt.Fprintf(hash, "%s %s %t\n", route, pages[route].robots, indexable[route])
		for _, target := range sortedKeys(pages[route].contextual) {
			fmt.Fprintf(hash, "  %s\n", target)
		}
	}
	result.Digest = "sha256:" + hex.EncodeToString(hash.Sum(nil))
	return result, nil
}

func routeFamily(route string) string {
	switch {
	case strings.HasPrefix(route, "/postos/"):
		return "postos"
	case strings.HasPrefix(route, "/forum/"):
		return "forum"
	case cityRoutePath.MatchString(route):
		return "cidades"
	case strings.HasPrefix(route, "/precos/") && route != "/precos/":
		parts := strings.Split(strings.Trim(strings.TrimPrefix(route, "/precos/"), "/"), "/")
		switch {
		case route == parityRoute:
			return "paridade"
		case route == bulletinRoute:
			return "boletim"
		case strings.HasPrefix(route, bulletinRoute):
			return "boletim-arquivo"
		case len(parts) > 1 && parts[1] == "historico" && isFuelSlug(parts[0]):
			return "historico"
		case len(parts) == 1 && len(parts[0]) == 2:
			return "estados"
		case len(parts) == 2 && isFuelSlug(parts[0]):
			return "combustivel-estado"
		case len(parts) == 3 && isFuelSlug(parts[0]):
			return "combustivel-cidade"
		}
		return "combustiveis"
	default:
		return "hubs"
	}
}

// internalTarget normalizes a root-relative link to its path.
func internalTarget(href string) (string, bool) {
	if !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") {
		return "", false
	}
	href = strings.SplitN(href, "#", 2)[0]
	href = strings.SplitN(href, "?", 2)[0]
	return href, href != ""
}

func targetExists(target string, exists map[string]bool) bool {
	if isLandingRoute(target) {
		return true
	}
	rel := strings.TrimPrefix(target, "/")
	if strings.HasSuffix(target, "/") {
		rel += "index.html"
	}
	return exists[rel]
}

func mainContent(body []byte) []byte {
	start := bytes.Index(body, mainOpenMarker)
	if start < 0 {
		return nil
	}
	end := bytes.Index(body[start:], mainCloseMarker)
	if end < 0 {
		return nil
	}
	return body[start : start+end]
}

// sitemapRoutes maps every child-sitemap URL path to its loc.
func sitemapRoutes(dir string, exists map[string]bool, locales map[string]portalLocale) (map[string]string, error) {
	out := map[string]string{}
	if !exists["sitemap.xml"] {
		return out, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sitemap.xml"))
	if err != nil {
		return nil, err
	}
	var index sitemapIndexDoc
	if err := xml.Unmarshal(raw, &index); err != nil {
		return nil, fmt.Errorf("linkgraph: invalid sitemap index")
	}
	for _, ref := range index.Sitemaps {
		parsed, err := url.Parse(ref.Loc)
		if err != nil {
			return nil, fmt.Errorf("linkgraph: invalid sitemap index entry")
		}
		child := strings.TrimPrefix(parsed.Path, "/")
		partition := sitemapChildPath.FindStringSubmatch(child)
		if partition == nil || !exists[child] {
			return nil, fmt.Errorf("linkgraph: invalid child sitemap path")
		}
		language := partition[2]
		if language == "" {
			language = defaultPortalLocale
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(child)))
		if err != nil {
			return nil, fmt.Errorf("linkgraph: child sitemap unavailable")
		}
		var set sitemapSet
		if err := xml.Unmarshal(body, &set); err != nil {
			return nil, fmt.Errorf("linkgraph: invalid child sitemap")
		}
		for _, entry := range set.URLs {
			loc, err := url.Parse(entry.Loc)
			if err != nil {
				return nil, fmt.Errorf("linkgraph: invalid sitemap URL")
			}
			if err := checkSitemapPartition(loc.Path, partition[1], language, locales); err != nil {
				return nil, err
			}
			if _, duplicate := out[loc.Path]; duplicate {
				return nil, fmt.Errorf("linkgraph: duplicate sitemap URL %s", entry.Loc)
			}
			out[loc.Path] = entry.Loc
		}
	}
	return out, nil
}
