package domain

import (
	"cmp"
	"math"
	"slices"
)

// FuelMeasurement contains only consumption facts, never payer, identity
// or document data. InPeriod selects the closing day of a complete span.
type FuelMeasurement struct {
	HourMeter                                               bool
	ID, AssetID, Product, Unit, Segment                     string
	Approved, Valid, SingleTank, Compatible, Full, InPeriod bool
	// Refused says that the review refused the record although the fuel entered
	// the tank, so its quantity is known to be missing.
	Refused bool
	// Imported says that the company declared the fueling in a sheet: nobody
	// signed or reviewed it (B-BR-EMP-839). Timed says that its time is known.
	Imported, Timed bool
	// Unordered says that nothing tells its place among those of the same Day.
	Unordered                bool
	Day                      string
	Reading, Quantity, Cents int64
	// TankGroup counts the tanks of the vehicle that take the same products,
	// when there is more than one; Tank is the one this fueling names, or 0.
	TankGroup, Tank int
	// loneTank says that this full tank was the only full one of its group.
	loneTank bool
}

// OrderImportedDays decides the order inside each day that has an imported
// fueling without a time. Such fuelings follow their readings. When that is not
// possible the whole day has no order, and none of its fuelings gives a figure.
// Events come ordered by asset and time.
func OrderImportedDays(events []FuelMeasurement) {
	for from := 0; from < len(events); {
		to, untimed, comparable := from, false, true
		for ; to < len(events) && events[to].AssetID == events[from].AssetID && events[to].Day == events[from].Day; to++ {
			m := events[to]
			untimed = untimed || m.Imported && !m.Timed
			comparable = comparable && m.Imported && m.Valid && m.Segment != "" && m.Segment == events[from].Segment
		}
		day := events[from:to]
		from = to
		if len(day) < 2 || !untimed {
			continue
		}
		if comparable {
			slices.SortStableFunc(day, func(a, b FuelMeasurement) int { return cmp.Compare(a.Reading, b.Reading) })
			for i := 1; i < len(day); i++ {
				comparable = comparable && day[i-1].Reading < day[i].Reading
			}
		}
		if !comparable {
			for i := range day {
				day[i].Unordered = true
			}
		}
	}
}

// problem names the first missing evidence of one fueling, or "".
func (m FuelMeasurement) problem(hours bool) InsufficiencyReason {
	switch {
	case m.Unordered:
		return ReasonImportedOrder
	case m.Refused:
		return ReasonDeclaredGap
	case !m.Approved && !m.Imported:
		return ReasonPendingReview
	case m.Product == "CNG":
		return ReasonCNGUnsupported
	case m.Unit != "L" || m.Product == "" || m.AssetID == "" || m.Quantity <= 0 || m.Cents < 0:
		return ReasonMethodUnsupported
	case !m.SingleTank:
		return ReasonSharedUsage
	case !m.Compatible:
		return ReasonProductNotAccepted
	case m.Segment == "":
		return ReasonReadingMissing
	case !m.Valid || m.Reading < 0:
		return ReasonReadingSuspect
	case m.HourMeter != hours:
		return ReasonMeterChanged
	}
	return ""
}

// anchorTankGroups keeps as a full tank only the fueling that completed every
// tank of its group at one reading; the other full tanks of the group count as
// partial (BR-FUEL-036). Vehicles with one tank pass as they are.
func anchorTankGroups(events []FuelMeasurement, hours bool) []FuelMeasurement {
	if !slices.ContainsFunc(events, func(m FuelMeasurement) bool { return m.TankGroup > 1 }) {
		return events
	}
	events = slices.Clone(events)
	var at FuelMeasurement
	full, done := map[int]bool{}, false
	for i := range events {
		m := &events[i]
		if m.TankGroup < 2 {
			continue
		}
		if m.AssetID != at.AssetID || m.Product != at.Product || m.Segment != at.Segment || m.Reading != at.Reading {
			at, done = *m, false
			clear(full)
		}
		if !m.Full || m.problem(hours) != "" {
			continue
		}
		if m.Tank > 0 {
			full[m.Tank] = true
		}
		if !done && len(full) == m.TankGroup {
			done = true
			continue
		}
		m.Full, m.loneTank = false, true
	}
	return events
}

// ConsumptionSpan is the evidence between two full tanks of one vehicle. With a
// Reason it has no figure: usage, quantity and cost stay zero.
type ConsumptionSpan struct {
	AssetID, Product, OpenedBy, ClosedBy string
	HourMeter, InPeriod                  bool
	// Imported says that at least one of its fuelings was declared in a sheet.
	Imported                           bool
	Reason                             InsufficiencyReason
	OpeningReading, ClosingReading     int64
	Usage, QuantityMilli, CostCentavos int64
	Fuelings                           int
}

// ConsumptionTail is what one vehicle still waits for: the fuelings after its
// last full tank, or why it has no full tank to start from.
type ConsumptionTail struct {
	OpenedBy string
	Reason   InsufficiencyReason
	Fuelings int
}

// ConsumptionSpans consumes fuelings ordered by asset, effective time and
// receipt identity. All intervening supplies must remain visible, including
// ones waiting for review or without a linked reading (BR-FUEL-025..036).
func ConsumptionSpans(events []FuelMeasurement, hours bool) ([]ConsumptionSpan, map[string]ConsumptionTail) {
	events = anchorTankGroups(events, hours)
	spans, tails := []ConsumptionSpan{}, map[string]ConsumptionTail{}
	var opening FuelMeasurement
	var span ConsumptionSpan
	var last int64
	active := false
	for _, m := range events {
		if m.AssetID != opening.AssetID {
			active = false
		}
		problem := m.problem(hours)
		anchor := m.Full && problem == ""
		tail := tails[m.AssetID]
		tail.Fuelings++
		if active {
			span.Fuelings++
			span.Imported = span.Imported || m.Imported
			if m.Imported != opening.Imported {
				// No review or reading can still give this span a figure.
				span.Reason = ReasonImportedMix
			} else if span.Reason == "" {
				span.Reason = problem
			}
			if span.Reason == "" {
				switch {
				case m.Product != opening.Product:
					span.Reason = ReasonMixedProducts
				case m.Segment != opening.Segment:
					span.Reason = ReasonMeterChanged
				case m.Reading < last, anchor && m.Reading <= opening.Reading:
					span.Reason = ReasonReadingOrder
				case span.QuantityMilli > math.MaxInt64-m.Quantity, span.CostCentavos > math.MaxInt64-m.Cents:
					span.Reason = ReasonMethodUnsupported
				default:
					span.QuantityMilli += m.Quantity
					span.CostCentavos += m.Cents
					last = m.Reading
				}
			}
			tail.Reason = span.Reason
			if anchor {
				span.ClosedBy, span.InPeriod, span.ClosingReading = m.ID, m.InPeriod, m.Reading
				span.Usage = m.Reading - opening.Reading
				if span.Reason != "" {
					span.Usage, span.QuantityMilli, span.CostCentavos = 0, 0, 0
				}
				spans = append(spans, span)
			}
		} else if m.Full {
			// Without a start, the last full tank tells what was missing.
			tail.Reason = problem
		} else if m.loneTank {
			tail.Reason = ReasonTankGroupNotAnchored
		} else if tail.Reason == "" {
			tail.Reason = ReasonNoFullTank
		}
		if anchor {
			opening, last, active = m, m.Reading, true
			span = ConsumptionSpan{AssetID: m.AssetID, Product: m.Product, OpenedBy: m.ID, HourMeter: hours, Imported: m.Imported, OpeningReading: m.Reading}
			tail = ConsumptionTail{OpenedBy: m.ID}
		}
		tails[m.AssetID] = tail
	}
	return spans, tails
}

// ClosedIntervals keeps the measured spans that close in the period and counts
// the ones without enough evidence.
func ClosedIntervals(events []FuelMeasurement) ([]RatioInterval, int) {
	return closedIntervals(events, false)
}

// ClosedHourIntervals applies the same evidence rules to time-based fills.
func ClosedHourIntervals(events []FuelMeasurement) ([]RatioInterval, int) {
	return closedIntervals(events, true)
}

func closedIntervals(events []FuelMeasurement, hours bool) ([]RatioInterval, int) {
	var intervals []RatioInterval
	excluded := 0
	spans, _ := ConsumptionSpans(events, hours)
	for _, v := range spans {
		switch {
		case !v.InPeriod:
		case v.Reason != "":
			excluded++
		default:
			intervals = append(intervals, v.interval())
		}
	}
	return intervals, excluded
}

// interval is the ratio input of a span that has a figure.
func (v ConsumptionSpan) interval() RatioInterval {
	out := RatioInterval{ClosedBy: v.ClosedBy, AssetID: v.AssetID, Product: v.Product, QuantityMilli: v.QuantityMilli, CostCentavos: v.CostCentavos}
	if v.HourMeter {
		out.HourSeconds = v.Usage
	} else {
		out.DistanceM = v.Usage
	}
	return out
}
