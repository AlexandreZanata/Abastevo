// Package domain holds the road-cost rules of docs/product/road-costs.md.
package domain

import (
	"errors"
	"slices"
)

// ErrUnsupportedFreight means the act has no coefficient for the request.
var ErrUnsupportedFreight = errors.New("freight combination not covered by the act")

// Freight bounds: axle counts and distances a road trip in Brazil can have.
const (
	MinAxles          = 2
	MaxAxles          = 9
	MaxDistanceMeters = 12_000_000
)

// Coefficients are one cell of Annex II of ANTT Resolution 5.867/2020.
type Coefficients struct {
	// CCDE4 is the displacement coefficient in ten-thousandths of a real per km.
	CCDE4 int64 `json:"ccd_e4"`
	// CC is the loading and unloading coefficient in centavos.
	CC int64 `json:"cc"`
}

// CargoRow holds the coefficients of one cargo kind by axle count.
type CargoRow struct {
	Cargo string               `json:"cargo"`
	Axles map[int]Coefficients `json:"axles"`
}

// FreightTable is one of the four tables of the act.
type FreightTable struct {
	Code            string     `json:"code"`
	Combination     bool       `json:"combination"`
	HighPerformance bool       `json:"high_performance"`
	Rows            []CargoRow `json:"rows"`
}

// FreightFloor is the act in force.
type FreightFloor struct {
	Act                  string         `json:"act"`
	EffectiveFrom        string         `json:"effective_from"`
	DieselReferenceMilli int64          `json:"diesel_reference_milli"`
	SourceURL            string         `json:"source_url"`
	Tables               []FreightTable `json:"tables"`
}

// FreightRequest is one floor calculation.
type FreightRequest struct {
	DistanceMeters  int64
	Axles           int
	Cargo           string
	Combination     bool
	HighPerformance bool
	// EmptyReturnMeters is zero for a one-way quote.
	EmptyReturnMeters int64
}

// FreightQuote is the floor before tolls.
type FreightQuote struct {
	Table        string
	AxlesUsed    int
	Displacement int64
	Loading      int64
	EmptyReturn  int64
	Floor        int64
}

// Quote applies B-BR-ROAD-06. Every part is rounded half up to the centavo.
func (f FreightFloor) Quote(req FreightRequest) (FreightQuote, error) {
	if req.DistanceMeters <= 0 || req.DistanceMeters > MaxDistanceMeters ||
		req.EmptyReturnMeters < 0 || req.EmptyReturnMeters > MaxDistanceMeters ||
		req.Axles < MinAxles || req.Axles > MaxAxles {
		return FreightQuote{}, ErrUnsupportedFreight
	}
	for _, table := range f.Tables {
		if table.Combination != req.Combination || table.HighPerformance != req.HighPerformance {
			continue
		}
		for _, row := range table.Rows {
			if row.Cargo != req.Cargo {
				continue
			}
			axles, ok := axleColumn(row.Axles, req.Axles)
			if !ok {
				return FreightQuote{}, ErrUnsupportedFreight
			}
			cell := row.Axles[axles]
			quote := FreightQuote{
				Table:        table.Code,
				AxlesUsed:    axles,
				Displacement: divRound(req.DistanceMeters*cell.CCDE4, 100_000),
				Loading:      cell.CC,
			}
			quote.EmptyReturn = divRound(req.EmptyReturnMeters*cell.CCDE4*92, 10_000_000)
			quote.Floor = quote.Displacement + quote.Loading + quote.EmptyReturn
			return quote, nil
		}
	}
	return FreightQuote{}, ErrUnsupportedFreight
}

// axleColumn follows art. 5, paragraph 5: the next lower column, or the next
// higher one when there is no lower column.
func axleColumn(columns map[int]Coefficients, axles int) (int, bool) {
	known := make([]int, 0, len(columns))
	for column := range columns {
		known = append(known, column)
	}
	if len(known) == 0 {
		return 0, false
	}
	slices.Sort(known)
	best := known[0]
	for _, column := range known {
		if column <= axles {
			best = column
		}
	}
	return best, true
}

// divRound divides non-negative integers rounding halves up.
func divRound(value, by int64) int64 {
	return (value + by/2) / by
}
