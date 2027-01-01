package portalgen

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/snapshot"
)

type overviewFuel struct {
	summaryRow
	Key, Short, Icon, National string
}

type overviewTown struct {
	Code  string           `json:"code"`
	Name  string           `json:"name"`
	Href  string           `json:"href"`
	Fuels map[string][]any `json:"fuels"`
}

type priceOverview struct {
	UF, Name, Place, Preposition string
	Count                        int
	States                       []stateLink
	Rows, Quick                  []overviewFuel
	Search                       []searchFuel
	Towns                        []overviewTown
	Figures                      map[string]map[string]any
	Fleet                        *fleetPanel
}

type fleetOption struct {
	ID, Name, Total, Change, Direction, Title string
	Count                                     int
	Selected                                  bool
}
type fleetPanel struct {
	fleetOption
	Edition, Month, Href, Mesh string
	Options                    []fleetOption
}

func pricePreposition(uf string) string {
	switch uf {
	case "AC", "AM", "AP", "CE", "DF", "ES", "MA", "PA", "PI", "PR", "RJ", "RN", "RS", "TO":
		return "no"
	case "BA", "PB":
		return "na"
	}
	return "em"
}

// Only a complete, same-origin edition can enable the selector. Partial
// releases retain the existing independently verified destination link.
func (g *generator) overviewFleet() ([]fleetOption, string, error) {
	routes := g.opts.MarketRoutes
	if routes["BR"] == "" {
		return nil, "", nil
	}
	ids := []string{"BR"}
	for _, id := range sortedKeys(routes) {
		if knownUF(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) != 28 {
		return nil, "", nil
	}
	lookup, err := fleet.OpenEmbedded()
	if err != nil {
		return nil, "", err
	}
	var options []fleetOption
	var month string
	for _, id := range ids {
		var place struct {
			Month  string
			Total  int
			Annual *struct {
				Delta   int
				Percent *float64
			}
		}
		raw := lookup(id)
		if len(raw) == 0 {
			return nil, "", nil
		}
		if err = json.Unmarshal(raw, &place); err != nil {
			return nil, "", err
		}
		month = place.Month
		name, area := "Brasil", "no Brasil"
		if id != "BR" {
			name = ufName(id) + " (" + id + ")"
			area = pricePreposition(id) + " " + ufName(id)
		}
		option := fleetOption{ID: id, Name: name, Total: groupThousands(int64(place.Total)), Count: place.Total, Title: "Frota registrada " + area, Change: "Sem dados para comparação", Direction: "none"}
		if diff := place.Annual; diff != nil {
			option.Change = "Base zero · sem percentual"
			if diff.Percent != nil {
				v := *diff.Percent
				sign := ""
				option.Direction = "flat"
				if diff.Delta > 0 {
					sign = "+"
					option.Direction = "up"
				} else if diff.Delta < 0 {
					sign = "−"
					v = -v
					option.Direction = "down"
				}
				option.Change = sign + strings.Replace(fmt.Sprintf("%.2f%%", v), ".", ",", 1)
				if v > 0 && v < .005 {
					option.Change = sign + "<0,01%"
				}
			}
		}
		options = append(options, option)
	}
	return options, month, nil
}

func (g *generator) panel(uf string) *fleetPanel {
	if len(g.fleetOptions) == 0 {
		return nil
	}
	date, err := time.Parse("2006-01", g.fleetMonth)
	if err != nil {
		return nil
	}
	names := []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
	p := &fleetPanel{Edition: g.fleetMonth, Month: fmt.Sprintf("%s de %d", names[date.Month()-1], date.Year()), Href: g.opts.MarketRoutes[uf], Options: append([]fleetOption(nil), g.fleetOptions...)}
	for i, opt := range p.Options {
		if opt.ID == uf {
			p.Options[i].Selected = true
			p.fleetOption = opt
			return p
		}
	}
	return nil
}

func meanLabel(row summaryRow) string {
	if !row.HasMean {
		return "—"
	}
	return brl(row.Mean)
}

func fuelIcon(code string) string {
	switch code {
	case "GASOLINE_ADDITIVED":
		return "gasoline_premium"
	case "GASOLINE_REGULAR", "GASOLINE_PREMIUM_GRADE", "ETHANOL", "DIESEL_S10", "DIESEL_S500", "CNG", "LPG_P13":
		return strings.ToLower(code)
	}
	return ""
}

func (g *generator) makeOverview(uf string, rows []summaryRow, towns []municipalityLink) *priceOverview {
	o := &priceOverview{UF: uf, States: g.priceStates, Figures: map[string]map[string]any{}, Fleet: g.panel(uf), Place: "no Brasil"}
	if uf != "BR" {
		o.Name = ufName(uf)
		o.Preposition = pricePreposition(uf)
		o.Place = o.Preposition + " " + o.Name
		for _, s := range o.States {
			if s.Code == uf {
				o.Count = s.Stations
			}
		}
	}
	selected := map[string]bool{}
	for _, row := range byFuelRank(rows) {
		key := fuelSlug(row.Code)
		if key == "" {
			key = strings.ToLower(row.Code)
		}
		f := overviewFuel{summaryRow: row, Key: key, Icon: fuelIcon(row.Code), National: "—"}
		info := map[string]any{"label": row.Fuel, "unit": unitShort(row.Unit), "code": row.Code}
		for _, area := range append([]stateLink{{Code: "BR"}}, o.States...) {
			if uf != "BR" && area.Code != "BR" && uf != area.Code {
				continue
			}
			base, ok := g.priceFigures[area.Code][row.Code]
			if !ok || base.Unit != row.Unit {
				continue
			}
			if area.Code == "BR" {
				f.National = meanLabel(base)
			}
			info[area.Code] = map[string]any{"count": base.Stations, "mean": meanLabel(base), "low": brl(base.Min), "high": brl(base.Max), "href": base.FuelHref}
		}
		o.Figures[key] = info
		switch row.Code {
		case "GASOLINE_REGULAR":
			f.Short = "Gasolina"
		case "ETHANOL":
			f.Short = "Etanol"
		case "DIESEL_S10":
			f.Short = "Diesel S10"
		}
		if f.Short != "" {
			o.Quick = append(o.Quick, f)
		}
		o.Rows = append(o.Rows, f)
		selected[row.Code] = true
	}
	for _, f := range g.searchFuels {
		if selected[f.Code] {
			o.Search = append(o.Search, f)
		}
	}
	for _, city := range towns {
		t := overviewTown{Code: city.Code, Name: city.Name, Href: city.Href, Fuels: map[string][]any{}}
		for _, r := range g.priceFigures[city.Code] {
			value := []any{r.Stations}
			if !r.Insufficient && r.HasMean {
				value = append(value, brl(r.Min), meanLabel(r), brl(r.Max))
			}
			t.Fuels[fuelSlug(r.Code)] = value
		}
		o.Towns = append(o.Towns, t)
	}
	return o
}

// Build a small lookup once per edition, never once per city or visitor.
func (g *generator) prepareOverview(summaries []analytics.Summary, states map[string]int) error {
	g.priceStates = stateLinks(summaries, states)
	g.priceFigures = map[string]map[string]summaryRow{}
	for _, s := range summaries {
		id := s.Geography.Code
		row := summaryForPrice(s, s.Geography.Level == analytics.LevelMunicipality)
		if s.Geography.Level == analytics.LevelNational {
			if hub, ok := g.fuelHubs[s.Fuel]; ok {
				row.FuelHref = hub.Href
			}
		} else if s.Geography.Level == analytics.LevelState {
			row.FuelHref = g.fuelStateHref(row.Code, id)
		}
		if g.priceFigures[id] == nil {
			g.priceFigures[id] = map[string]summaryRow{}
		}
		g.priceFigures[id][s.Fuel] = row
	}
	var err error
	g.fleetOptions, g.fleetMonth, err = g.overviewFleet()
	return err
}

const fleetEdition = snapshot.ReviewedManifest

func jsonPriceData(value any) (string, error) {
	raw, err := json.Marshal(value)
	return string(raw), err
}

func priceFleetTemplate() string {
	const options = `{{range .Options}}<option value="{{.ID}}"{{if .Selected}} selected{{end}} data-count="{{.Count}}" data-title="{{.Title}}" data-total="{{.Total}}" data-change="{{.Change}}" data-direction="{{.Direction}}">{{.Name}}</option>{{end}}`
	return fmt.Sprintf(`{{define "priceFleet"}}%s{{end}}`, strings.NewReplacer("{{.Options}}", options, "{{.Arrow}}", `{{template "priceArrow"}}`).Replace(sharedFleet))
}
