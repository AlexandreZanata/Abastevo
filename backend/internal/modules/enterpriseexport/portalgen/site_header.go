package portalgen

import (
	"fmt"
	"strings"
)

//go:generate cp ../../../../../contracts/i18n/site-header.json assets/site-header.json

const headerContractPath = "assets/site-header.json"

// headerEntry is one destination of the public site header. The landing and
// the portal read the same contract (B-BR-SEO-76), so an entry added to the
// site cannot be missing here.
type headerEntry struct {
	ID    string
	Label string
	Href  string
	Note  string
}

func loadHeaderContract() (map[string][]headerEntry, error) {
	var contract struct {
		Version int
		Locales map[string][]headerEntry
	}
	if err := readLocaleJSON(localizationAssets, headerContractPath, &contract); err != nil {
		return nil, err
	}
	if contract.Version != 1 || len(contract.Locales[defaultPortalLocale]) == 0 {
		return nil, fmt.Errorf("portalgen: unsupported header contract")
	}
	for locale, entries := range contract.Locales {
		if len(entries) == 0 || entries[0].ID != "prices" {
			return nil, fmt.Errorf("portalgen: header contract of %s must start with the prices", locale)
		}
	}
	return contract.Locales, nil
}

// siteNavigation is the header of a page: every entry of the site when the
// portal shares it, only the portal's own prices otherwise (B-BR-SEO-65).
func (g *generator) siteNavigation(locale, route string) []moduleLink {
	entries := g.header[locale]
	if g.opts.LandingURL == "" && len(entries) > 0 {
		entries = entries[:1]
	}
	links := make([]moduleLink, 0, len(entries))
	for _, entry := range entries {
		link := moduleLink{Label: entry.Label, Href: entry.Href, Note: entry.Note, Current: currentMark(entry.Href, route)}
		if entry.ID != "prices" && strings.HasPrefix(entry.Href, "/") {
			link.Href = g.landingPrefix + entry.Href
		}
		links = append(links, link)
	}
	return links
}

// portugueseNavigation adds what a build without the public site shows: the
// official slice has no prices, and a standalone export links its methodology.
func (g *generator) portugueseNavigation(route string) []moduleLink {
	links := g.siteNavigation(defaultPortalLocale, route)
	own := func(label, href string) moduleLink {
		return moduleLink{Label: label, Href: href, Current: currentMark(href, route)}
	}
	if g.opts.OfficialOnly {
		links[0] = own("Fiscalização", "/fiscalizacao/")
	}
	if g.opts.LandingURL == "" {
		links = append(links, own("Metodologia", "/metodologia/"))
	}
	return links
}

// currentMark is the aria-current of a header entry: "page" on its own page,
// "true" on the pages below it.
func currentMark(href, route string) string {
	switch {
	case href == route:
		return "page"
	case strings.HasPrefix(href, "/") && strings.HasPrefix(route, href):
		return "true"
	default:
		return ""
	}
}
