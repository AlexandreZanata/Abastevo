package portalgen

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// openingAnswer is the first paragraph of the Brazil, state and city pages
// (B-BR-SEO-81). It must make sense away from its page, so it names the
// survey, the place, the unit and the source beside each figure. where is the
// place with its preposition and few is a city below the municipal minimum,
// whose page shows no summary. weekSummary is the longer reading of the pages
// of one fuel.
func (g *generator) openingAnswer(l portalLocale, where string, rows []summaryRow, stations int, few bool) string {
	if g.latest == nil || len(rows) == 0 {
		return ""
	}
	period := l.period(g.latest.SurveyStart, g.latest.SurveyEnd)
	minimum := l.integer(minMunicipality)
	if few {
		return strings.Join([]string{
			l.text("answer.few", "period", period, "stations", l.stationCount(stations), "where", where),
			l.text("answer.minimum", "minimum", minimum), l.answerSource(false),
		}, " ")
	}
	means, prices := []string{}, []string{}
	for _, row := range openingFuels(rows) {
		spread := l.answerPrice(row.Min)
		if row.Min != row.Max {
			spread = l.text("answer.spread", "min", l.answerPrice(row.Min), "max", l.answerPrice(row.Max))
		}
		fuel, count := lowerFirst(l.fuel(row.Code)), l.stationCount(row.Stations)
		if l.Code == defaultPortalLocale {
			fuel = fuelName(row.Code)
		}
		if row.HasMean {
			means = append(means, l.text("answer.mean", "mean", l.answerPrice(row.Mean), "unit", l.unit(row.Unit), "fuel", fuel, "spread", spread, "stations", count))
		} else {
			prices = append(prices, l.text("answer.price", "spread", spread, "unit", l.unit(row.Unit), "fuel", fuel, "stations", count))
		}
	}
	sentences := []string{}
	if len(means) > 0 {
		sentences = append(sentences, l.text("answer.means", "period", period, "where", where, "means", l.join(means)))
	}
	switch {
	case len(prices) == 0:
	case len(means) > 0:
		sentences = append(sentences, l.text("answer.noMean", "minimum", minimum, "prices", l.join(prices)))
	default:
		sentences = append(sentences, l.text("answer.prices", "period", period, "where", where, "prices", l.join(prices)),
			l.text("answer.minimum", "minimum", minimum))
	}
	return strings.Join(append(sentences, l.answerSource(len(means) > 0)), " ")
}

// inState names the state as a state: two of them have the name of their
// capital. The Federal District is not a state.
func (l portalLocale) inState(uf string) string {
	if uf == "DF" {
		return l.text("answer.inFederalDistrict")
	}
	name := ufName(uf)
	if l.Code == defaultPortalLocale {
		name = ofState(uf)
	}
	return l.text("answer.inState", "place", name)
}

// ofState is the name of a state after "estado": "do Acre", "da Bahia" or
// "de Goiás".
func ofState(uf string) string {
	switch uf {
	case "AC", "AM", "AP", "CE", "ES", "MA", "PA", "PI", "PR", "RJ", "RN", "RS", "TO":
		return "do " + ufName(uf)
	case "BA", "PB":
		return "da " + ufName(uf)
	default:
		return "de " + ufName(uf)
	}
}

// openingFuels keeps the two fuels that most drivers compare, and without them
// the first fuel of the page.
func openingFuels(rows []summaryRow) []summaryRow {
	ranked := byFuelRank(rows)
	kept := []summaryRow{}
	for _, row := range ranked {
		if row.Code == "GASOLINE_REGULAR" || row.Code == "ETHANOL" {
			kept = append(kept, row)
		}
	}
	if len(kept) == 0 {
		return ranked[:1]
	}
	return kept
}

func (l portalLocale) answerSource(mean bool) string {
	parts := []string{l.text("source") + " " + l.text("agency") + "."}
	if mean {
		parts = append(parts, l.text("citation.mean"))
	}
	return strings.Join(append(parts, l.text("answer.notLive")), " ")
}

// answerPrice writes a price as the tables of the same language do, with a
// no-break space: on a phone the line could end between "R$" and the number.
func (l portalLocale) answerPrice(milli int64) string {
	price := l.money(milli)
	if l.Code == defaultPortalLocale {
		price = brl(milli)
	}
	return strings.Replace(price, "R$ ", "R$\u00a0", 1)
}

func (l portalLocale) join(items []string) string {
	if len(items) == 2 {
		return l.text("answer.and", "first", items[0], "second", items[1])
	}
	return items[0]
}

// lowerFirst puts a fuel name inside a sentence and keeps an acronym.
func lowerFirst(value string) string {
	first, size := utf8.DecodeRuneInString(value)
	if second, _ := utf8.DecodeRuneInString(value[size:]); !unicode.IsLower(second) {
		return value
	}
	return string(unicode.ToLower(first)) + value[size:]
}
