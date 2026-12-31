package portalgen

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	officialdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// The year of the price history series on the pages of one fuel (B-BR-HIST-18):
// a chart made here, without script or inline style, and the same figures in
// text.

const (
	trendWindow = 52
	// trendMinimumWeeks is the fewest shown weeks that make a block.
	trendMinimumWeeks = 2
	trendBrazil       = "BR"
)

// The plot is 1000 units wide, stretched to the page, and trendPlotHigh to
// trendPlotLow tall in pixels.
const (
	trendPlotLeft  = 10
	trendPlotWidth = 980
	trendPlotHigh  = 8
	trendPlotLow   = 162
)

// ibgeStates maps the two digits that open a municipality code to its state.
var ibgeStates = map[string]string{
	"11": "RO", "12": "AC", "13": "AM", "14": "RR", "15": "PA", "16": "AP", "17": "TO",
	"21": "MA", "22": "PI", "23": "CE", "24": "RN", "25": "PB", "26": "PE", "27": "AL", "28": "SE", "29": "BA",
	"31": "MG", "32": "ES", "33": "RJ", "35": "SP", "41": "PR", "42": "SC", "43": "RS",
	"50": "MS", "51": "MT", "52": "GO", "53": "DF",
}

// trendKey is the place of a chart, BR, a state or a municipality code, and its
// fuel. The unit is the one of the fuel's pages.
type trendKey struct{ area, fuel string }

// trendPoint is one shown week; slot 51 is the newest week of the window.
type trendPoint struct {
	slot     int
	stations int64
	mean     int64
}

type trendData struct {
	// newest is the start of the newest week of the series.
	newest time.Time
	series map[trendKey][]trendPoint
	// weeks is the calendar that the points of years index, and years keeps
	// every shown week for monthly tables (B-BR-HIST-19/20).
	weeks []time.Time
	// ends holds the last day of each of these weeks.
	ends  []string
	years map[trendKey][]enterpriseexport.PriceHistoryPoint
}

// trendView is the block of one page in one language.
type trendView struct {
	Title, Basis, Unit, Period    string
	Latest, Low, High, Change     string
	Summary                       string
	Line, Dots                    string
	Top, Bottom, FromDate, ToDate string
}

// trendPlace is the place of a fuel page that this build writes, or "".
func (g *generator) trendPlace(series enterpriseexport.PriceHistorySeries) string {
	switch series.Level {
	case officialapp.SeriesCountry:
		return trendBrazil
	case officialapp.SeriesState:
		if uf := ibgeStates[series.Area]; g.fuelStatePages[areaKey(series.Fuel, uf)] {
			return uf
		}
	case officialapp.SeriesCity:
		if g.fuelCityPages[areaKey(series.Fuel, series.Area)] {
			return series.Area
		}
	}
	return ""
}

// loadTrends keeps the newest 52 weeks of the series that have a page, and all
// the weeks of eligible monthly tables. A snapshot without the section gives
// none. A section that does not match the
// manifest stops the build.
func (g *generator) loadTrends(manifest enterpriseexport.Manifest) (trendData, error) {
	data := trendData{series: map[trendKey][]trendPoint{}, years: map[trendKey][]enterpriseexport.PriceHistoryPoint{}}
	if pin := manifest.Sources.PriceHistory; pin != nil {
		for _, week := range pin.Weeks {
			start, err := parseDay(week.SurveyStart)
			if err != nil {
				return data, enterpriseexport.ErrUnverifiedSnapshot
			}
			data.weeks = append(data.weeks, start)
			data.ends = append(data.ends, week.SurveyEnd)
			if start.After(data.newest) {
				data.newest = start
			}
		}
	}
	ctx := g.opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	err := enterpriseexport.ReadPriceHistory(ctx, g.opts.SnapshotDir, manifest, func(series enterpriseexport.PriceHistorySeries) error {
		place := g.trendPlace(series)
		if hub, ok := g.fuelHubs[series.Fuel]; place == "" || !ok || hub.Unit != series.Unit {
			return nil
		}
		points := []trendPoint{}
		years := []enterpriseexport.PriceHistoryPoint{}
		for _, point := range series.Points {
			back := weeksBetween(data.weeks[point[0]], data.newest)
			mean, shown := officialdomain.SeriesMean(point[1], point[2])
			if !shown {
				continue
			}
			years = append(years, point)
			if back >= trendWindow {
				continue
			}
			next := trendPoint{slot: trendWindow - 1 - back, stations: point[1], mean: mean}
			if last := len(points) - 1; last >= 0 && points[last].slot >= next.slot {
				points[last] = next
				continue
			}
			points = append(points, next)
		}
		if len(points) >= trendMinimumWeeks {
			data.series[trendKey{place, series.Fuel}] = points
		}
		minimum := trendMinimumWeeks
		if series.Level == officialapp.SeriesCity {
			minimum = historyIndexableWeeks
		}
		if len(years) >= minimum {
			data.years[trendKey{place, series.Fuel}] = years
		}
		return nil
	})
	return data, err
}

// hasPriceHistory reports whether this build shows the series, so that the
// methodology describes it only then.
func (g *generator) hasPriceHistory() bool { return len(g.trends.series)+len(g.trends.years) > 0 }

// trend builds the block of one place and fuel in one language; nil without a
// series.
func (g *generator) trend(locale portalLocale, area, place, fuel string) *trendView {
	points := g.trends.series[trendKey{area, fuel}]
	if len(points) == 0 {
		return nil
	}
	money := locale.money
	if locale.Code == defaultPortalLocale {
		money = brl
	}
	date := func(slot int) string {
		return locale.date(g.trends.newest.AddDate(0, 0, -7*(trendWindow-1-slot)).Format(time.DateOnly))
	}
	first, last := points[0], points[len(points)-1]
	low, high := first, first
	for _, point := range points {
		if point.mean <= low.mean {
			low = point
		}
		if point.mean >= high.mean {
			high = point
		}
	}
	change := locale.text("trend.flat", "from", date(first.slot), "to", date(last.slot))
	switch delta := last.mean - first.mean; {
	case delta > 0:
		change = locale.text("trend.up", "from", date(first.slot), "to", date(last.slot), "price", money(delta))
	case delta < 0:
		change = locale.text("trend.down", "from", date(first.slot), "to", date(last.slot), "price", money(-delta))
	}
	view := &trendView{
		Title:  locale.text("trend.title", "fuel", locale.fuel(fuel), "place", place),
		Basis:  locale.text("trend.basis"),
		Unit:   locale.text("trend.unit", "unit", locale.unit(g.fuelHubs[fuel].Unit)),
		Period: locale.text("trend.period", "from", date(0), "to", date(trendWindow-1), "shown", strconv.Itoa(len(points))),
		Latest: locale.text("trend.latest", "price", money(last.mean), "date", date(last.slot), "stations", locale.integer(int(last.stations))),
		Low:    locale.text("trend.low", "price", money(low.mean), "date", date(low.slot)),
		High:   locale.text("trend.high", "price", money(high.mean), "date", date(high.slot)),
		Change: change,
		Top:    money(high.mean), Bottom: money(low.mean),
		FromDate: date(0), ToDate: date(trendWindow - 1),
	}
	view.Summary = strings.Join([]string{view.Title + ".", view.Period, view.Latest, view.Low, view.High}, " ")
	view.Line, view.Dots = trendPaths(points, low.mean, high.mean)
	return view
}

// trendPaths draws one run of consecutive weeks as one subpath, so a gap is
// never crossed, and marks the runs of a single week and the last week.
func trendPaths(points []trendPoint, low, high int64) (line, dots string) {
	at := func(point trendPoint) string {
		x := trendPlotLeft + point.slot*trendPlotWidth/(trendWindow-1)
		y := int64(trendPlotHigh+trendPlotLow) / 2
		if high > low {
			y = trendPlotLow - (point.mean-low)*(trendPlotLow-trendPlotHigh)/(high-low)
		}
		return strconv.Itoa(x) + " " + strconv.FormatInt(y, 10)
	}
	var path, marks strings.Builder
	for i, point := range points {
		starts := i == 0 || points[i-1].slot != point.slot-1
		ends := i == len(points)-1 || points[i+1].slot != point.slot+1
		if starts {
			path.WriteString("M" + at(point))
		} else {
			path.WriteString("L" + at(point))
		}
		if (starts && ends) || i == len(points)-1 {
			marks.WriteString("M" + at(point) + "h0")
		}
	}
	return path.String(), marks.String()
}
