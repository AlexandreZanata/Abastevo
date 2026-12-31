package portalgen

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	officialdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// The history pages of one fuel in Brazil or a state (B-BR-HIST-19): the
// change against earlier weeks and monthly tables of up to two years.

// historyIndexableWeeks is the fewest shown weeks of an indexable history page.
const historyIndexableWeeks = 26

var monthNames = [...]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho",
	"julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

type historyChange struct {
	Label, Date, Mean, Delta string
}

type historyMonth struct {
	Name           string
	Weeks          int
	Low, Mean, Top string
}

type historyYear struct {
	Year   int
	Months []historyMonth
}

type priceHistoryPage struct {
	pageBase
	H1, Lead, Latest string
	ObservedWeeks    int
	Changes          []historyChange
	Years            []historyYear
}

// historyRoute is the history page of a fuel in Brazil or in a state. The state
// comes last: /precos/{fuel}/{uf}/historico/ would be a city to the App Links
// of installed Android apps.
func historyRoute(fuel, place string) string {
	if place == trendBrazil {
		return fuelRoute(fuel) + "historico/"
	}
	return fuelRoute(fuel) + "historico/" + strings.ToLower(place) + "/"
}

// historyHref is the history page of a place when this build has it.
func (g *generator) historyHref(fuel, place string) string {
	if len(g.trends.years[trendKey{place, fuel}]) == 0 {
		return ""
	}
	if _, ok := g.fuelHubs[fuel]; !ok {
		return ""
	}
	if place != trendBrazil && (!g.statePages[place] || !g.fuelStatePages[areaKey(fuel, place)]) {
		return ""
	}
	return historyRoute(fuel, place)
}

func historyLabel(fuel, place string) string {
	where := "no Brasil"
	if place != trendBrazil {
		where = "em " + ufName(place)
	}
	return "Histórico mensal do preço " + fuelAreaPhrase(fuel) + " " + where
}

// historyStates lists the states that have a history page of the fuel.
func (g *generator) historyStates(fuel string) []string {
	states := []string{}
	for uf := range g.statePages {
		if g.historyHref(fuel, uf) != "" {
			states = append(states, uf)
		}
	}
	sort.Strings(states)
	return states
}

// historyModule links the history pages of a fuel in the given places; its
// links are empty when the build has none of them.
func (g *generator) historyModule(title, fuel string, places ...string) linkModule {
	links := []moduleLink{}
	for _, place := range places {
		if href := g.historyHref(fuel, place); href != "" {
			links = append(links, moduleLink{Label: historyLabel(fuel, place), Href: href})
		}
	}
	return linkModule{Title: title, Links: links}
}

// signedBRL is a price difference with its share of the earlier price.
func signedBRL(delta, earlier int64) string {
	sign, size := "+", delta
	if delta < 0 {
		sign, size = "-", -delta
	}
	if delta == 0 {
		sign = ""
	}
	tenths := (size*2000 + earlier) / (2 * earlier)
	return sign + brl(size) + " (" + sign + strconv.FormatInt(tenths/10, 10) + "," + strconv.FormatInt(tenths%10, 10) + "%)"
}

// historyChanges compares the newest shown week with the weeks 4, 12 and 52
// before it; a week without figures is never replaced by a neighbour.
func (g *generator) historyChanges(points []enterpriseexport.PriceHistoryPoint) []historyChange {
	last := points[len(points)-1]
	newest := g.trends.weeks[last[0]]
	byBack := map[int]enterpriseexport.PriceHistoryPoint{}
	for _, point := range points {
		byBack[weeksBetween(g.trends.weeks[point[0]], newest)] = point
	}
	mean, _ := officialdomain.SeriesMean(last[1], last[2])
	changes := []historyChange{}
	for _, back := range []int{4, 12, 52} {
		change := historyChange{
			Label: "Há " + strconv.Itoa(back) + " semanas", Date: newest.AddDate(0, 0, -7*back).Format("02/01/2006"),
			Mean: "Sem dado nesta semana", Delta: "—",
		}
		if point, ok := byBack[back]; ok {
			earlier, _ := officialdomain.SeriesMean(point[1], point[2])
			change.Date = g.trends.weeks[point[0]].Format("02/01/2006")
			change.Mean, change.Delta = brl(earlier), signedBRL(mean-earlier, earlier)
		}
		changes = append(changes, change)
	}
	return changes
}

func weeksBetween(from, to time.Time) int {
	// Two windows rarely start on other weekdays; round to weeks.
	return (int(to.Sub(from).Hours()/24) + 3) / 7
}

// historyYears groups the weeks by the month in which their survey starts, from
// the first shown month to the newest month of the series, newest first.
func (g *generator) historyYears(points []enterpriseexport.PriceHistoryPoint) []historyYear {
	type sums struct{ weeks, sellers, total, low, high int64 }
	month := func(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }
	months := map[int]sums{}
	for _, point := range points {
		at := month(g.trends.weeks[point[0]])
		m := months[at]
		if m.weeks == 0 || point[3] < m.low {
			m.low = point[3]
		}
		m.weeks, m.sellers, m.total, m.high = m.weeks+1, m.sellers+point[1], m.total+point[2], max(m.high, point[4])
		months[at] = m
	}
	years := []historyYear{}
	for at := month(g.trends.newest); at >= month(g.trends.weeks[points[0][0]]); at-- {
		year := at / 12
		if len(years) == 0 || years[len(years)-1].Year != year {
			years = append(years, historyYear{Year: year})
		}
		row := historyMonth{Name: monthNames[at%12]}
		if m, ok := months[at]; ok {
			mean, _ := officialdomain.SeriesMean(m.sellers, m.total)
			row.Weeks, row.Low, row.Mean, row.Top = int(m.weeks), brl(m.low), brl(mean), brl(m.high)
		}
		years[len(years)-1].Months = append(years[len(years)-1].Months, row)
	}
	return years
}

func (g *generator) generateHistory() error {
	for _, hub := range g.orderedFuelHubs() {
		if g.historyHref(hub.Code, trendBrazil) != "" {
			if err := g.generateHistoryPage(hub, trendBrazil); err != nil {
				return err
			}
		}
		for _, uf := range g.historyStates(hub.Code) {
			if err := g.generateHistoryPage(hub, uf); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *generator) generateHistoryPage(hub fuelHubLink, place string) error {
	points := g.trends.years[trendKey{place, hub.Code}]
	phrase, where := fuelAreaPhrase(hub.Code), "no Brasil"
	crumbs := []crumb{{Label: "Preços", Href: "/precos/"}, {Label: hub.Label, Href: hub.Href}}
	if place != trendBrazil {
		where = "em " + ufName(place)
		crumbs = append(crumbs, crumb{Label: ufName(place), Href: fuelStateRoute(hub.Code, place)})
	}
	crumbs = append(crumbs, crumb{Label: "Histórico", Current: true})
	h1 := "Histórico do preço " + phrase + " " + where
	last := points[len(points)-1]
	mean, _ := officialdomain.SeriesMean(last[1], last[2])
	newest := g.trends.weeks[last[0]].Format("02/01/2006")
	latest := "Semana iniciada em " + newest + ": média de " + brl(mean) + " em " + groupThousands(last[1]) + " postos pesquisados."
	survey := g.currentSurvey(true)
	survey.Start, survey.End, survey.Series = g.trends.weeks[points[0][0]].Format(time.DateOnly), g.trends.ends[last[0]], true
	base := g.newBase(pageSpec{
		Route: historyRoute(hub.Code, place),
		Facts: indexFacts{Family: familyHistory, HasCurrentData: true, ObservedWeeks: len(points)},
		Title: h1, HeadTitle: fitTitle(h1+" – mês a mês", h1),
		Description: composeDescription("Preço "+phrase+" "+where+" mês a mês, em até dois anos de pesquisas semanais da ANP.",
			"Média de "+brl(mean)+" na semana de "+newest+"."),
		Active: "precos", Crumbs: crumbs, LastMod: g.dataDate, Survey: survey,
	})
	states := []string{}
	for _, uf := range g.historyStates(hub.Code) {
		if uf != place {
			states = append(states, uf)
		}
	}
	others := []moduleLink{}
	if place != trendBrazil {
		if href := g.historyHref(hub.Code, trendBrazil); href != "" {
			others = append(others, moduleLink{Label: historyLabel(hub.Code, trendBrazil), Href: href})
		}
	}
	for _, other := range g.orderedFuelHubs() {
		if href := g.historyHref(other.Code, place); href != "" && other.Code != hub.Code {
			others = append(others, moduleLink{Label: historyLabel(other.Code, place), Href: href})
		}
	}
	current := moduleLink{Label: "Preço " + phrase + " por estado nesta pesquisa", Href: hub.Href}
	if place != trendBrazil {
		current = moduleLink{Label: "Preço " + phrase + " em " + ufName(place) + " nesta pesquisa", Href: fuelStateRoute(hub.Code, place)}
	}
	base.Modules = []linkModule{
		g.historyModule(hub.Label+": histórico por estado", hub.Code, states...),
		{Title: "Veja também", Links: append(others, current)},
		g.priceGuides(" "+where, []string{hub.Code}),
	}
	items := []listItem{}
	for _, module := range base.Modules[:2] {
		for _, link := range module.Links {
			items = append(items, listItem{Name: link.Label, Href: link.Href})
		}
	}
	data := priceHistoryPage{
		pageBase: base, H1: h1, Latest: latest, ObservedWeeks: len(points),
		Lead: "Média semanal " + phrase + " " + where + ", em R$ por " + unitLabel(hub.Unit) +
			", de todos os postos pesquisados pela ANP com cidade conhecida. Cálculo Abastevo; não é preço ao vivo nem estatística oficial da ANP.",
		Changes: g.historyChanges(points), Years: g.historyYears(points),
	}
	var err error
	if data.pageBase, err = g.collectionBase(data.pageBase, items); err != nil {
		return err
	}
	return g.writeRoute("priceHistory", data)
}

// historyTemplate is the page of B-BR-HIST-19.
const historyTemplate = `{{define "priceHistory"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap" data-observed-weeks="{{.ObservedWeeks}}">
  <h1>{{.H1}}</h1>
  <p class="lead">{{.Lead}}</p>
  <p class="lead">{{.Latest}}</p>
  <h2>Variação da média semanal</h2>
  <div class="table-wrap"><table>
    <caption>Semana mais recente comparada com semanas anteriores; uma semana sem dado não é substituída. A ANP não pesquisa sempre os mesmos postos: a diferença entre duas médias não é a variação de preço dos mesmos postos</caption>
    <thead><tr><th scope="col">Comparação</th><th scope="col">Semana</th><th scope="col" class="num">Média</th><th scope="col" class="num">Diferença até a mais recente</th></tr></thead>
    <tbody>{{range .Changes}}<tr><td>{{.Label}}</td><td>{{.Date}}</td><td class="num">{{.Mean}}</td><td class="num">{{.Delta}}</td></tr>{{end}}</tbody>
  </table></div>
  {{template "historyMonths" .Years}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}. Cálculo Abastevo para médias, menores e maiores preços e variações.</p>{{template "updated" .}}</div>
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "historyMonths"}}
  {{range .}}<h2>Preços por mês em {{.Year}}</h2>
  <div class="table-wrap"><table>
    <caption>Cada semana conta no mês em que a pesquisa começa; um mês sem dado não é preço zero</caption>
    <thead><tr><th scope="col">Mês</th><th scope="col" class="num">Semanas com dado</th><th scope="col" class="num">Menor preço</th><th scope="col" class="num">Média</th><th scope="col" class="num">Maior preço</th></tr></thead>
    <tbody>{{range .Months}}<tr><td>{{.Name}}</td>{{if .Weeks}}<td class="num">{{.Weeks}}</td><td class="num">{{.Low}}</td><td class="num">{{.Mean}}</td><td class="num">{{.Top}}</td>{{else}}<td colspan="4">Sem dado neste mês</td>{{end}}</tr>{{end}}</tbody>
  </table></div>{{end}}
  <p class="muted">Média: soma dos preços dividida pelo número de postos. Só entram semanas, lugares e combustíveis com pelo menos 5 postos.</p>
{{end}}`
