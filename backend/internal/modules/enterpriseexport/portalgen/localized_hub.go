package portalgen

import (
	"slices"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
)

// localizedSummaryRow is one fuel of the national summary on a section page.
type localizedSummaryRow struct {
	Fuel, Href, Unit         string
	Stations, Min, Mean, Max string
	Small                    bool
}

type localizedDoc struct {
	Index       docIndex
	Sections    []localizedDocSection
	Publication string
}

type localizedDocSection struct {
	ID, Title string
	Blocks    []localizedDocBlock
	Note      *localizedDocBlock
}

type localizedDocBlock struct{ Title, Body string }

type localizedCardCell struct {
	Label string
	localizedCell
}

// summaryCards is the short form of the price table; the full one, with
// observations and spread, stays on the page inside a disclosure.
func (p localizedPortal) summaryCards(rows []summaryRow) []localizedSummaryRow {
	full := p.prices(rows, "", "search.national")
	out := make([]localizedSummaryRow, 0, len(rows))
	for i, row := range rows {
		entry := localizedSummaryRow{
			Fuel: p.fuel(row.Code), Href: full.Rows[i][0].Href, Small: row.Insufficient,
			Stations: p.integer(row.Stations), Min: p.money(row.Min), Max: p.money(row.Max),
			Mean: p.optionalPrice(row.Mean, row.HasMean),
		}
		if row.Unit != "L" {
			entry.Unit = p.unit(row.Unit)
		}
		out = append(out, entry)
	}
	return out
}

func (p localizedPortal) summaryDetail(rows []summaryRow) []localizedTable {
	if len(rows) == 0 {
		return nil
	}
	return []localizedTable{p.prices(rows, "", "search.national")}
}

func (p localizedPortal) methodologyDoc(data *localizedPage) *localizedDoc {
	block := func(key string) localizedDocBlock {
		return localizedDocBlock{Title: p.text("methodology." + key + ".title"), Body: p.text("methodology." + key + ".body")}
	}
	fines := p.text("hub.method.fines.none")
	if p.official != nil {
		fines = p.text("hub.method.fines.published", "edition", p.official.Manifest.Edition)
	}
	labels := [6]string{}
	for i, key := range [...]string{"sources", "dates", "sample", "mean", "fines", "corrections"} {
		labels[i] = p.text("hub.method.sections." + key)
	}
	source := block("source")
	source.Title = p.text("hub.method.prices")
	sections := []localizedDocSection{
		{Blocks: []localizedDocBlock{
			source,
			{Title: p.text("hub.method.registry"), Body: p.text("hub.method.registry.body")},
			{Title: p.text("hub.method.finesTitle"), Body: fines},
		}, Note: &localizedDocBlock{Title: p.text("hub.method.date.title"), Body: p.text("hub.method.date.body")}},
		{Blocks: []localizedDocBlock{block("dates")}},
		{Blocks: []localizedDocBlock{block("sample")}},
		{Blocks: []localizedDocBlock{block("mean"), block("calculations")}},
		{Blocks: []localizedDocBlock{{Body: p.text("fiscal.limits")}, block("limits")}},
		{Blocks: []localizedDocBlock{block("revisions"), block("privacy")}},
	}
	if p.hasPriceHistory() {
		sections[3].Blocks = append(sections[3].Blocks, block("history"))
	}
	index := methodologyIndex(p.text("hub.method.onthispage"), labels)
	for i := range sections {
		sections[i].ID, sections[i].Title = index.Links[i].Href[1:], labels[i]
	}
	return &localizedDoc{
		Index: index, Sections: sections,
		Publication: p.text("publication.snapshot", "hash", data.InputHash, "version", analytics.MetricsVersion, "publication", data.PublishedAt),
	}
}

// splitInsights shows the coverage answer large and lists the rest beside it.
func (p localizedPortal) splitInsights(data *localizedPage) {
	if len(data.Notes) == 0 {
		return
	}
	featured := data.Notes[0]
	if p.latest != nil {
		featured.Figure = p.integer(p.coverage.StationCount)
		featured.FigureUnit = p.text("explorer.stations")
		if p.coverage.StationCount == 1 {
			featured.FigureUnit = p.text("explorer.station")
		}
		featured.Summary = p.text("hub.insights.summary", "prices", p.integer(p.coverage.IncludedObservations))
	}
	data.Featured, data.Others = &featured, data.Notes[1:]
}

func (p localizedPortal) fiscalCards(table localizedTable) [][]localizedCardCell {
	cards := make([][]localizedCardCell, 0, len(table.Rows))
	for _, row := range table.Rows {
		card := make([]localizedCardCell, len(row))
		for i, cell := range row {
			card[i] = localizedCardCell{Label: table.Headers[i], localizedCell: cell}
		}
		cards = append(cards, card)
	}
	return cards
}

// dropModule removes a link list the section page already shows as rows.
func (page *localizedPage) dropModule(title string) {
	page.Modules = slices.DeleteFunc(page.Modules, func(module linkModule) bool { return module.Title == title })
}
