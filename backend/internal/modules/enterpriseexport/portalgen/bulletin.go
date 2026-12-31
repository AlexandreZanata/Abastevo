package portalgen

import (
	"fmt"
	"sort"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
)

// The gasoline bulletin for the press (B-BR-SEO-13): for the current survey,
// the city with the lowest and the city with the highest sample mean of
// regular gasoline in each state, and the Brazil lists. It compares dated
// sample means; it never names a station or speaks of a live price.
const (
	bulletinRoute    = "/precos/boletim-gasolina/"
	bulletinLabel    = "Boletim da gasolina por estado"
	bulletinListSize = 5
)

// bulletinCity is one ranked city: it has the municipal minimum of regular
// gasoline stations, so it also has its fuel by city page.
type bulletinCity struct {
	Code, Name, Label, Href string
	Mean                    int64
	Stations                int
	// Position is the place in its Brazil list, from 1.
	Position int
}

type bulletinState struct {
	Name, Href      string
	Mean            int64
	HasMean         bool
	Stations        int
	Ranked          int
	Lowest, Highest *bulletinCity
}

type bulletinPlan struct {
	nationalMean     int64
	nationalStations int
	ranked           []bulletinCity
	byState          map[string][]bulletinCity
	states           []analytics.Summary
}

type bulletinPage struct {
	Regional string
	pageBase
	Heading          string
	Lead             string
	NationalMean     int64
	NationalStations int
	Lowest, Highest  []bulletinCity
	States           []bulletinState
	Citation         string
	// Dated marks the page of one past week, whose own address expires.
	Dated        bool
	GasolineHref string
}

// rankBulletinCities orders cities by mean, then name, then IBGE code.
func rankBulletinCities(cities []bulletinCity) []bulletinCity {
	ranked := append([]bulletinCity(nil), cities...)
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Mean != ranked[j].Mean {
			return ranked[i].Mean < ranked[j].Mean
		}
		if ranked[i].Name != ranked[j].Name {
			return ranked[i].Name < ranked[j].Name
		}
		return ranked[i].Code < ranked[j].Code
	})
	return ranked
}

// highestFirst orders ranked cities by mean, highest first, keeping the
// name and code order inside a tie.
func highestFirst(ranked []bulletinCity) []bulletinCity {
	ordered := append([]bulletinCity(nil), ranked...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Mean > ordered[j].Mean })
	return ordered
}

// bulletinLists returns up to n cities with the lowest mean and up to n with
// the highest; the second list never repeats a city of the first.
func bulletinLists(ranked []bulletinCity, n int) (lowest, highest []bulletinCity) {
	count := min(n, len(ranked))
	lowest = append([]bulletinCity(nil), ranked[:count]...)
	rest := highestFirst(ranked[count:])
	highest = append([]bulletinCity(nil), rest[:min(n, len(rest))]...)
	return lowest, highest
}

// bulletinExtremes returns the lowest and the highest city of a ranked list.
func bulletinExtremes(ranked []bulletinCity) (bulletinCity, bulletinCity) {
	return ranked[0], highestFirst(ranked)[0]
}

// planBulletin decides, before any page is written, whether this build has
// the bulletin, so /precos/ and the gasoline pages can link it.
func (g *generator) planBulletin(summaries []analytics.Summary) {
	g.bulletin = g.bulletinOf(summaries, true)
}

// bulletinOf ranks one survey, or returns nil when it does not meet the
// bulletin rule. The current bulletin lists only what has a page in this build;
// a dated one (current false) names a state or city without a page unlinked.
func (g *generator) bulletinOf(summaries []analytics.Summary, current bool) *bulletinPlan {
	plan := &bulletinPlan{byState: map[string][]bulletinCity{}}
	hasNational := false
	for _, summary := range summaries {
		if summary.Fuel != parityGasoline || summary.Unit != "L" {
			continue
		}
		switch summary.Geography.Level {
		case analytics.LevelNational:
			if summary.Geography.Code == "BR" {
				plan.nationalMean, hasNational = summaryMean(summary)
				plan.nationalStations = summary.StationCount
			}
		case analytics.LevelState:
			if !current || g.fuelStateHref(parityGasoline, summary.Geography.Code) != "" {
				plan.states = append(plan.states, summary)
			}
		case analytics.LevelMunicipality:
			code := summary.Geography.Code
			mean, ok := summaryMean(summary)
			city := g.cities[code]
			href := g.fuelCityHref(parityGasoline, code)
			if !ok || city == nil || (current && href == "") {
				continue
			}
			row := bulletinCity{Code: code, Name: city.Name, Label: placeLabel(city.Name, city.UF), Href: href, Mean: mean, Stations: summary.StationCount}
			plan.ranked = append(plan.ranked, row)
			plan.byState[city.UF] = append(plan.byState[city.UF], row)
		}
	}
	if !hasNational || len(plan.ranked) < 2 {
		return nil
	}
	plan.ranked = rankBulletinCities(plan.ranked)
	for uf, cities := range plan.byState {
		plan.byState[uf] = rankBulletinCities(cities)
	}
	sort.Slice(plan.states, func(i, j int) bool { return plan.states[i].Geography.Code < plan.states[j].Geography.Code })
	return plan
}

func (g *generator) hasBulletinPage() bool { return g.bulletin != nil }

// bulletinModule links the bulletin from the regular gasoline hub and the
// ratio page.
func (g *generator) bulletinModule() linkModule {
	if !g.hasBulletinPage() {
		return linkModule{}
	}
	return linkModule{Title: "Imprensa", Links: []moduleLink{{Label: bulletinLabel, Href: bulletinRoute}}}
}

func (g *generator) generateBulletin() error {
	plan := g.bulletin
	if plan == nil {
		return nil
	}
	title := bulletinLabel
	description := composeDescription(
		"Cidade com a menor e com a maior média da gasolina comum em cada estado, na pesquisa ANP "+g.periodPhrase()+".",
		"Brasil: "+brl(plan.nationalMean)+" por litro.")
	base := g.newBase(pageSpec{
		Route: bulletinRoute, Facts: indexFacts{Family: familyBulletin, HasCurrentData: true},
		Title: title, HeadTitle: fitTitle(title+" – ANP "+g.surveyDate, title), Description: description, Active: "precos",
		Crumbs: []crumb{{Label: "Preços", Href: "/precos/"}, {Label: "Boletim da gasolina", Current: true}}, LastMod: g.dataDate, Survey: g.currentSurvey(true),
	})
	base.Modules = g.bulletinModules()
	data := g.bulletinContent(plan, base, g.period)
	data.Heading = "Boletim da gasolina: menor e maior média por estado"
	data.Regional = driverComparison(plan.byState["MT"], g.period)
	items := make([]listItem, 0, len(data.Lowest)+len(data.Highest))
	for _, row := range append(append([]bulletinCity{}, data.Lowest...), data.Highest...) {
		items = append(items, listItem{Name: "Gasolina comum em " + row.Label, Href: row.Href})
	}
	var err error
	if data.pageBase, err = g.collectionBase(data.pageBase, items); err != nil {
		return err
	}
	return g.writeRoute("bulletin", data)
}

// bulletinContent is the data of one survey week's bulletin. The citation
// always gives the permanent address, with the week it quotes.
func (g *generator) bulletinContent(plan *bulletinPlan, base pageBase, period string) bulletinPage {
	states := make([]bulletinState, 0, len(plan.states))
	for _, summary := range plan.states {
		uf := summary.Geography.Code
		row := bulletinState{
			Name: placeLabel(ufName(uf), uf), Href: g.fuelStateHref(parityGasoline, uf),
			Stations: summary.StationCount, Ranked: len(plan.byState[uf]),
		}
		row.Mean, row.HasMean = summaryMean(summary)
		if cities := plan.byState[uf]; len(cities) >= 2 {
			low, high := bulletinExtremes(cities)
			row.Lowest, row.Highest = &low, &high
		}
		states = append(states, row)
	}
	lowest, highest := bulletinLists(plan.ranked, bulletinListSize)
	for i := range lowest {
		lowest[i].Position = i + 1
	}
	for i := range highest {
		highest[i].Position = i + 1
	}
	lead := "Média da amostra da gasolina comum por litro na pesquisa da ANP"
	citation := "Fonte: ANP, Levantamento de Preços de Combustíveis"
	if period != "" {
		lead += " de " + period
		citation += ", pesquisa de " + period
	}
	gasoline := ""
	if hub, ok := g.fuelHubs[parityGasoline]; ok {
		gasoline = hub.Href
	}
	return bulletinPage{
		pageBase: base,
		Lead: lead + ": em cada estado, a cidade com a menor e a com a maior média. Só entram cidades com pelo menos 5 postos na amostra." +
			" Não é preço ao vivo nem estatística oficial da ANP.",
		NationalMean: plan.nationalMean, NationalStations: plan.nationalStations,
		Lowest: lowest, Highest: highest, States: states,
		Citation:     citation + ". Médias da amostra calculadas pelo Abastevo: " + g.siteURL + bulletinRoute,
		GasolineHref: gasoline,
	}
}

// Both cities must qualify independently in this single survey.
func driverComparison(rows []bulletinCity, period string) string {
	var cuiaba, varzea bulletinCity
	for _, city := range rows {
		switch city.Code {
		case "5103403":
			cuiaba = city
		case "5108402":
			varzea = city
		}
	}
	if period == "" || cuiaba.Stations < minMunicipality || varzea.Stations < minMunicipality {
		return ""
	}
	diff := max(cuiaba.Mean, varzea.Mean) - min(cuiaba.Mean, varzea.Mean)
	return fmt.Sprintf("Gasolina comum na pesquisa da ANP de %s. Média em Cuiabá (%d postos) de %s/L e em Várzea Grande (%d postos) de %s/L. Diferença estimada de %s em 50 L, sem o custo do desvio. Confira o preço na bomba.",
		period, cuiaba.Stations, brl(cuiaba.Mean), varzea.Stations, brl(varzea.Mean), brlCents((diff*50+5)/10))
}
