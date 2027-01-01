package domain

import (
	"cmp"
	"math"
	"slices"
)

// FuelPurchase is what one fueling adds to the volume of its product.
type FuelPurchase struct {
	Product, Unit, State string
	QuantityMilli        int64
}

// ProductVolume is the approved volume of one product in one unit. Exceeded says
// that the sum does not fit, so the line has no figure.
type ProductVolume struct {
	Product, Unit     string
	QuantityMilli     int64
	Approved, Pending int
	Excluded          map[string]int
	Exceeded          bool
}

// VolumeByProduct gives one line for each product and unit, and never a sum
// across them (BR-KPI-006, IND-002).
func VolumeByProduct(purchases []FuelPurchase) []ProductVolume {
	type key struct{ product, unit string }
	lines := map[key]*ProductVolume{}
	for _, p := range purchases {
		k := key{p.Product, p.Unit}
		v := lines[k]
		if v == nil {
			v = &ProductVolume{Product: p.Product, Unit: p.Unit, Excluded: map[string]int{}}
			lines[k] = v
		}
		switch p.State {
		case "APPROVED":
			v.Approved++
			if p.QuantityMilli <= 0 || v.QuantityMilli > math.MaxInt64-p.QuantityMilli {
				v.Exceeded = true
				continue
			}
			v.QuantityMilli += p.QuantityMilli
		case "SUBMITTED", "IN_REVIEW":
			v.Pending++
		default:
			v.Excluded[p.State]++
		}
	}
	out := make([]ProductVolume, 0, len(lines))
	for _, v := range lines {
		if v.Exceeded {
			v.QuantityMilli = 0
		}
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b ProductVolume) int {
		return cmp.Or(cmp.Compare(a.Product, b.Product), cmp.Compare(a.Unit, b.Unit))
	})
	return out
}

// ProductIntervals are the closed intervals of one product, with the ones that
// have no figure counted by what they miss. Unsupported says that the method
// does not measure this product.
type ProductIntervals struct {
	Product     string
	Intervals   []RatioInterval
	Excluded    map[InsufficiencyReason]int
	Unsupported bool
}

// IntervalsByProduct divides the spans that close in the period by product, so
// that each product has its own ratio of sums (BR-KPI-004, BR-KPI-006). A
// product bought in the period without a closed span has a line without
// intervals.
func IntervalsByProduct(events []FuelMeasurement, hours bool) []ProductIntervals {
	lines := map[string]*ProductIntervals{}
	line := func(product string) *ProductIntervals {
		p := lines[product]
		if p == nil {
			p = &ProductIntervals{Product: product, Excluded: map[InsufficiencyReason]int{}}
			lines[product] = p
		}
		return p
	}
	for _, m := range events {
		if m.InPeriod && m.Approved && m.HourMeter == hours {
			p := line(m.Product)
			p.Unsupported = p.Unsupported || m.Unit != "L" || m.Product == "CNG"
		}
	}
	spans, _ := ConsumptionSpans(events, hours)
	for _, v := range spans {
		switch {
		case !v.InPeriod:
		case v.Reason != "":
			line(v.Product).Excluded[v.Reason]++
		default:
			p := line(v.Product)
			p.Intervals = append(p.Intervals, v.interval())
		}
	}
	out := make([]ProductIntervals, 0, len(lines))
	for _, v := range lines {
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b ProductIntervals) int { return cmp.Compare(a.Product, b.Product) })
	return out
}
