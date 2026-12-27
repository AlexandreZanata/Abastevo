// Package domain holds the road-cost rules of docs/product/road-costs.md.
package domain

import "errors"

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

// FreightClass selects the table, row and axle column independently of the route.
type FreightClass struct {
	Axles           int
	Cargo           string
	Combination     bool
	HighPerformance bool
}

// FreightRate holds the applicable coefficients for both directions.
type FreightRate struct {
	table string
	axles int
	cell  Coefficients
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

// Rate rejects unsupported cargo before a caller spends a route search.
func (f FreightFloor) Rate(req FreightClass) (FreightRate, error) {
	if req.Axles < MinAxles || req.Axles > MaxAxles {
		return FreightRate{}, ErrUnsupportedFreight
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
				return FreightRate{}, ErrUnsupportedFreight
			}
			return FreightRate{table: table.Code, axles: axles, cell: row.Axles[axles]}, nil
		}
	}
	return FreightRate{}, ErrUnsupportedFreight
}

// Quote applies B-BR-ROAD-06. A one-way request has zero return metres.
// Each component is rounded once to the nearest centavo, half up.
func (r FreightRate) Quote(distanceMeters, emptyReturnMeters int64) (FreightQuote, error) {
	if r.axles == 0 || distanceMeters <= 0 || distanceMeters > MaxDistanceMeters ||
		emptyReturnMeters < 0 || emptyReturnMeters > MaxDistanceMeters {
		return FreightQuote{}, ErrUnsupportedFreight
	}
	quote := FreightQuote{
		Table: r.table, AxlesUsed: r.axles,
		Displacement: divRound(distanceMeters*r.cell.CCDE4, 100_000),
		Loading:      r.cell.CC,
		EmptyReturn:  divRound(emptyReturnMeters*r.cell.CCDE4*92, 10_000_000),
	}
	quote.Floor = quote.Displacement + quote.Loading + quote.EmptyReturn
	return quote, nil
}

// axleColumn follows art. 5, paragraph 5: the next lower column, or the next
// higher one when there is no lower column.
func axleColumn(columns map[int]Coefficients, axles int) (int, bool) {
	if _, ok := columns[axles]; ok {
		return axles, true
	}
	var lower, higher int
	var hasLower, hasHigher bool
	for column := range columns {
		if column < axles {
			if !hasLower || column > lower {
				lower, hasLower = column, true
			}
		} else if !hasHigher || column < higher {
			higher, hasHigher = column, true
		}
	}
	if hasLower {
		return lower, true
	}
	return higher, hasHigher
}

// divRound divides non-negative integers rounding halves up.
func divRound(value, by int64) int64 {
	return (value + by/2) / by
}
