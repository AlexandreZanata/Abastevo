package portalgen

import (
	"slices"
	"strings"
)

// Guide links per fuel family (B-BR-SEO-68).

const (
	guideRoutePrefix = "/guias/"
	guideCities      = guideRoutePrefix + "precos-diferentes-entre-cidades/"
)

// fuelGuideRoutes lists the landing guides of the fuels a price page shows, in
// a stable order, followed by the guide on differences between cities.
func fuelGuideRoutes(codes []string) []string {
	has := func(match ...string) bool {
		return slices.ContainsFunc(codes, func(code string) bool { return slices.Contains(match, code) })
	}
	regular, additive, premium := has("GASOLINE_REGULAR"), has("GASOLINE_ADDITIVED"), has("GASOLINE_PREMIUM_GRADE")
	ethanol, diesel := has("ETHANOL"), has("DIESEL_S10", "DIESEL_S500")
	routes := []string{}
	add := func(wanted bool, slug string) {
		if wanted {
			routes = append(routes, guideRoutePrefix+slug+"/")
		}
	}
	add(regular || additive, "gasolina-comum-ou-aditivada")
	add(regular || additive || premium, "como-e-formado-o-preco-da-gasolina")
	add(diesel, "diesel-s10-ou-s500")
	add(has("CNG"), "gnv-compensa")
	add(regular || ethanol, "etanol-ou-gasolina")
	add(regular || additive || premium || ethanol || diesel, "icms-sobre-combustiveis")
	return append(routes, guideCities)
}

// guideLinks adds the guides of codes that links does not have yet.
func guideLinks(links []moduleLink, codes []string) []moduleLink {
	for _, route := range fuelGuideRoutes(codes) {
		if !slices.ContainsFunc(links, func(link moduleLink) bool { return link.Href == route }) {
			links = append(links, moduleLink{Label: landingGuideLabels[route], Href: route})
		}
	}
	return links
}

func rowFuels(rows []summaryRow) []string {
	codes := make([]string, 0, len(rows))
	for _, row := range rows {
		codes = append(codes, row.Code)
	}
	return codes
}

// addFamilyGuides links the same guides on a translated page, in its language.
func (p localizedPortal) addFamilyGuides(page *localizedPage, codes []string) {
	if p.opts.LandingURL == "" {
		return
	}
	for _, route := range fuelGuideRoutes(codes) {
		link := p.localizedEditorialResource(route)
		link.Label = p.text("guide." + strings.Trim(strings.TrimPrefix(route, guideRoutePrefix), "/"))
		page.appendModule(p.text("section.related"), link)
	}
}
