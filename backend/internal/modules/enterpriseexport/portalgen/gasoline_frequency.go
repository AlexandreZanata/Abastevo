package portalgen

import (
	"math"
	"slices"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

const frequencyWeeks = 5

type gasolineFrequency struct {
	Count int
	Weeks [frequencyWeeks]gasolineReading
}

type gasolineReading struct {
	Start, End         string
	Price, MedianTwice int64
	Stations           int
	Low                bool
}

// B-BR-SEO-74. Use the already selected revision for each week and the
// complete listed sample for each city, before any display limits.
func gasolineFrequencies(weeks []surveyWeek, stations map[string]enterpriseexport.Station, prices map[string][]enterpriseexport.Price) map[string]*gasolineFrequency {
	if len(weeks) < frequencyWeeks {
		return nil
	}
	index := make(map[string]int, frequencyWeeks)
	for i, w := range weeks[:frequencyWeeks] {
		if i > 0 && !adjacentSurveys(&w.revision, &weeks[i-1].revision) {
			return nil
		}
		index[w.revision.RevisionID] = i
	}
	type sample [frequencyWeeks][]int64
	samples := make(map[string]*sample)
	records := make(map[string]*gasolineFrequency)
	for id, own := range prices {
		station, ok := stations[id]
		city := station.MunicipalityCode
		if !ok || !station.Listed() || city == "" || station.State == "" {
			continue
		}
		var latest [frequencyWeeks]*enterpriseexport.Price
		for j := range own {
			p := &own[j]
			i, ok := index[p.RevisionID]
			if !ok || p.FuelProduct != parityGasoline || !validOfficialPrice(*p, weeks[i].revision) {
				continue
			}
			if latest[i] == nil || newerPrice(*p, *latest[i]) {
				latest[i] = p
			}
		}
		var record gasolineFrequency
		complete := true
		for i, p := range latest {
			if p == nil || p.AmountMilliBRL <= 0 || p.AmountMilliBRL > math.MaxInt64/2 {
				complete = false
				continue
			}
			if samples[city] == nil {
				samples[city] = new(sample)
			}
			samples[city][i] = append(samples[city][i], p.AmountMilliBRL)
			w := weeks[i].revision
			record.Weeks[i] = gasolineReading{Start: w.SurveyStart, End: w.SurveyEnd, Price: p.AmountMilliBRL}
		}
		if complete {
			records[id] = &record
		}
	}
	for _, s := range samples {
		for _, v := range s {
			slices.Sort(v)
		}
	}
	for id, r := range records {
		s := samples[stations[id].MunicipalityCode]
		for i, v := range s {
			n := len(v)
			if n < minMunicipality {
				delete(records, id)
				break
			}
			row := &r.Weeks[i]
			row.Stations = n
			row.MedianTwice = v[(n-1)/2] + v[n/2]
			// Compare 2*price with 99% of twice the median. Subtracting
			// ceil(medianTwice/100) avoids overflow and preserves half mills.
			row.Low = 2*row.Price <= row.MedianTwice-1-(row.MedianTwice-1)/100
			if row.Low {
				r.Count++
			}
		}
	}
	return records
}

type gasolineFrequencyView struct {
	Locale        portalLocale
	Count, Period string
	Rows          []frequencyRow
}

type frequencyRow struct {
	Period, StationPrice, Sample, Status string
}

func (r *gasolineFrequency) view(l portalLocale) *gasolineFrequencyView {
	if r == nil {
		return nil
	}
	v := &gasolineFrequencyView{Locale: l, Count: l.text("frequency.count", "count", l.integer(r.Count)), Period: l.period(r.Weeks[frequencyWeeks-1].Start, r.Weeks[0].End)}
	for _, week := range r.Weeks {
		median := l.money(week.MedianTwice / 2)
		if week.MedianTwice%2 != 0 {
			// money suppresses a trailing zero in the third decimal place.
			if (week.MedianTwice/2)%10 == 0 {
				median += "0"
			}
			median += "5"
		}
		status := "frequency.other"
		if week.Low {
			status = "frequency.low"
		}
		v.Rows = append(v.Rows, frequencyRow{
			Period:       l.period(week.Start, week.End),
			StationPrice: l.money(week.Price),
			Sample:       l.text("frequency.sample", "n", l.integer(week.Stations), "median", median),
			Status:       l.text(status),
		})
	}
	return v
}

func (r *gasolineFrequency) label(l portalLocale) string {
	return l.text("explorer.frequency", "count", l.integer(r.Count))
}

// An older price in the same survey must not inherit the latest comparison.
func (r *gasolineFrequency) matches(price int64) bool {
	return r != nil && r.Weeks[0].Price == price
}
