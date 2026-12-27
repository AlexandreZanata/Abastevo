package portalgen

import (
	"math"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// B-BR-SEO-70 describes the intersection separately from the two full
// samples. Never feed this result back into the full-sample comparison.
type matchedGasoline struct {
	Count, Up, Down, Same     int
	Result                    string
	Before, After, Difference int64
}

type gasolinePair struct{ before, after int64 }

// Classify the change of the unrounded means. The number of stations
// cancels out. Round the 0.5% threshold up to the next whole milli-BRL.
func gasolineBand(before, after int64) string {
	threshold := (before + 199) / 200
	switch {
	case after-before >= threshold:
		return "Alta"
	case before-after >= threshold:
		return "Queda"
	default:
		return "Variação abaixo de 0,5%"
	}
}

func readGasolineGroup(pairs []gasolinePair) *matchedGasoline {
	if len(pairs) < minMunicipality {
		return nil
	}
	view := &matchedGasoline{Count: len(pairs)}
	var before, after int64
	// Also leave room for the half-up rounding in sampleMean.
	limit := (int64(math.MaxInt64) - int64(len(pairs))) / 2
	for _, p := range pairs {
		if p.before <= 0 || p.after <= 0 || p.before > limit-before || p.after > limit-after {
			return nil
		}
		before += p.before
		after += p.after
		switch {
		case p.after > p.before:
			view.Up++
		case p.after < p.before:
			view.Down++
		default:
			view.Same++
		}
	}
	band := gasolineBand(before, after)
	for _, p := range pairs {
		if gasolineBand(before-p.before, after-p.after) != band {
			return view
		}
	}
	view.Result = band
	view.Before, _ = sampleMean(before, len(pairs))
	view.After, _ = sampleMean(after, len(pairs))
	// Use the displayed means for the difference, just as in B-BR-SEO-10.
	if band == "Alta" {
		view.Difference = view.After - view.Before
	}
	if band == "Queda" {
		view.Difference = view.Before - view.After
	}
	return view
}

func adjacentSurveys(previous, current *enterpriseexport.Revision) bool {
	if previous == nil || current == nil {
		return false
	}
	start, err := parseDay(previous.SurveyStart)
	return err == nil && previous.SurveyEnd == start.AddDate(0, 0, 6).Format("2006-01-02") &&
		current.SurveyStart == start.AddDate(0, 0, 7).Format("2006-01-02") &&
		current.SurveyEnd == start.AddDate(0, 0, 13).Format("2006-01-02")
}

// Use the same station registry and the same latest valid observation
// per station, fuel and unit as the current price table. Index once per build.
func (g *generator) priorGasoline(snapshot enterpriseexport.Snapshot, stations map[string]enterpriseexport.Station) (map[string]int64, error) {
	if !adjacentSurveys(g.previous, g.latest) {
		return nil, nil
	}
	observations, err := latestObservations(snapshot, g.previous, stations)
	if err != nil {
		return nil, err
	}
	prior := make(map[string]int64)
	for _, item := range observations {
		if item.price.FuelProduct == parityGasoline && item.price.Unit == "L" {
			prior[item.price.StationID] = item.price.AmountMilliBRL
		}
	}
	return prior, nil
}

func (v *comparisonView) matchGasoline(current []observation, prior map[string]int64) {
	if v == nil || len(prior) == 0 || len(v.Rows) != 1 {
		return
	}
	row := v.Rows[0]
	if row.Code != parityGasoline || row.Comparable || row.CurrentStations != len(current) {
		return
	}
	pairs := make([]gasolinePair, 0, len(current))
	for _, item := range current {
		if before, ok := prior[item.price.StationID]; ok {
			pairs = append(pairs, gasolinePair{before, item.price.AmountMilliBRL})
		}
	}
	v.Matched = readGasolineGroup(pairs)
}
