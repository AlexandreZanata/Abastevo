package domain

import "math"

// FuelMeasurement contains only consumption facts, never payer, identity
// or document data. InPeriod selects the closing day of a complete span.
type FuelMeasurement struct {
	HourMeter                                               bool
	ID, AssetID, Product, Unit, Segment                     string
	Approved, Valid, SingleTank, Compatible, Full, InPeriod bool
	// Refused says that the review refused the record although the fuel entered
	// the tank, so its quantity is known to be missing.
	Refused                  bool
	Reading, Quantity, Cents int64
}

// problem names the first missing evidence of one fueling, or "".
func (m FuelMeasurement) problem(hours bool) InsufficiencyReason {
	switch {
	case m.Refused:
		return ReasonDeclaredGap
	case !m.Approved:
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

// ConsumptionSpan is the evidence between two full tanks of one vehicle. With a
// Reason it has no figure: usage, quantity and cost stay zero.
type ConsumptionSpan struct {
	AssetID, Product, OpenedBy, ClosedBy string
	HourMeter, InPeriod                  bool
	Reason                               InsufficiencyReason
	OpeningReading, ClosingReading       int64
	Usage, QuantityMilli, CostCentavos   int64
	Fuelings                             int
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
			if span.Reason == "" {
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
		} else if tail.Reason == "" {
			tail.Reason = ReasonNoFullTank
		}
		if anchor {
			opening, last, active = m, m.Reading, true
			span = ConsumptionSpan{AssetID: m.AssetID, Product: m.Product, OpenedBy: m.ID, HourMeter: hours, OpeningReading: m.Reading}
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
			interval := RatioInterval{ClosedBy: v.ClosedBy, AssetID: v.AssetID, Product: v.Product, QuantityMilli: v.QuantityMilli, CostCentavos: v.CostCentavos}
			if hours {
				interval.HourSeconds = v.Usage
			} else {
				interval.DistanceM = v.Usage
			}
			intervals = append(intervals, interval)
		}
	}
	return intervals, excluded
}
