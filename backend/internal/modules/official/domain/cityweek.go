package domain

import (
	"sort"
	"time"
)

// CityObservation is one valid row of the official sheet, placed in its city.
type CityObservation struct {
	MunicipalityCode string
	Station          string // any stable identity of the seller in the sheet
	Product          string
	Unit             string
	AmountMilli      int64
	CollectedOn      time.Time
	SourceRow        int
}

// CityWeek is the average of one fuel in one city in one survey week.
type CityWeek struct {
	MunicipalityCode string
	Product          string
	Unit             string
	Stations         int
	Observations     int // every valid row, also a second price of one seller
	SumMilli         int64
	MinMilli         int64
	MaxMilli         int64
}

// CitySellers counts the sellers of each city, each once whatever it sells.
func CitySellers(rows []CityObservation) map[string]int {
	type seller struct{ city, station string }
	seen, out := map[seller]bool{}, map[string]int{}
	for _, row := range rows {
		if key := (seller{row.MunicipalityCode, row.Station}); !seen[key] {
			seen[key] = true
			out[row.MunicipalityCode]++
		}
	}
	return out
}

// CityWeeks averages the sheet by city and fuel (B-BR-HIST-04). Each station
// counts once, with its newest collection and, on the same day, its first row.
func CityWeeks(rows []CityObservation) []CityWeek {
	type seller struct{ city, product, unit, station string }
	type group struct{ city, product, unit string }
	newest := make(map[seller]CityObservation, len(rows))
	observed := map[group]int{}
	for _, row := range rows {
		observed[group{row.MunicipalityCode, row.Product, row.Unit}]++
		key := seller{row.MunicipalityCode, row.Product, row.Unit, row.Station}
		kept, seen := newest[key]
		if !seen || row.CollectedOn.After(kept.CollectedOn) ||
			row.CollectedOn.Equal(kept.CollectedOn) && row.SourceRow < kept.SourceRow {
			newest[key] = row
		}
	}
	groups := map[group]CityWeek{}
	for key, row := range newest {
		id := group{key.city, key.product, key.unit}
		week, seen := groups[id]
		if !seen {
			week = CityWeek{MunicipalityCode: key.city, Product: key.product, Unit: key.unit, Observations: observed[id],
				MinMilli: row.AmountMilli, MaxMilli: row.AmountMilli}
		}
		week.Stations++
		week.SumMilli += row.AmountMilli
		week.MinMilli = min(week.MinMilli, row.AmountMilli)
		week.MaxMilli = max(week.MaxMilli, row.AmountMilli)
		groups[id] = week
	}
	out := make([]CityWeek, 0, len(groups))
	for _, week := range groups {
		out = append(out, week)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.MunicipalityCode != b.MunicipalityCode {
			return a.MunicipalityCode < b.MunicipalityCode
		}
		if a.Product != b.Product {
			return a.Product < b.Product
		}
		return a.Unit < b.Unit
	})
	return out
}
