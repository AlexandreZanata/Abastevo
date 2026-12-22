package domain

import "math"

// FuelMeasurement contains only consumption facts, never payer, identity
// or document data. InPeriod selects the closing day of a complete span.
type FuelMeasurement struct {
	HourMeter                                               bool
	ID, AssetID, Product, Unit, Segment                     string
	Approved, Valid, SingleTank, Compatible, Full, InPeriod bool
	Reading, Quantity, Cents                                int64
}

func (m FuelMeasurement) measured() bool {
	return m.Approved && m.Valid && m.Unit == "L" && m.Product != "" && m.SingleTank && m.Compatible &&
		m.AssetID != "" && m.Segment != "" && m.Reading >= 0 && m.Quantity > 0 && m.Cents >= 0
}

// ClosedIntervals consumes fuelings ordered by asset, effective time and
// receipt identity. All intervening supplies must remain visible, including
// ones waiting for review or without a linked reading (BR-FUEL-025..036).
func ClosedIntervals(events []FuelMeasurement) ([]RatioInterval, int) {
	return closedIntervals(events, false)
}

// ClosedHourIntervals applies the same evidence rules to time-based fills.
func ClosedHourIntervals(events []FuelMeasurement) ([]RatioInterval, int) {
	return closedIntervals(events, true)
}

func closedIntervals(events []FuelMeasurement, hours bool) ([]RatioInterval, int) {
	var intervals []RatioInterval
	var opening FuelMeasurement
	var last, quantity, cents int64
	var active, valid bool
	excluded := 0
	for _, m := range events {
		measured := m.HourMeter == hours && m.measured()
		anchor := m.Full && measured
		if m.AssetID != opening.AssetID {
			active = false
		}
		if active {
			valid = valid && measured && m.Segment == opening.Segment && m.Product == opening.Product && m.Reading >= last &&
				quantity <= math.MaxInt64-m.Quantity && cents <= math.MaxInt64-m.Cents
			if valid {
				quantity += m.Quantity
				cents += m.Cents
				last = m.Reading
			}
			if anchor && m.InPeriod {
				if !valid || m.Reading <= opening.Reading {
					excluded++
				} else {
					span := RatioInterval{ClosedBy: m.ID, AssetID: m.AssetID, Product: m.Product, QuantityMilli: quantity, CostCentavos: cents}
					if hours {
						span.HourSeconds = m.Reading - opening.Reading
					} else {
						span.DistanceM = m.Reading - opening.Reading
					}
					intervals = append(intervals, span)
				}
			}
		}
		if anchor {
			opening, last, quantity, cents = m, m.Reading, 0, 0
			active, valid = true, true
		}
	}
	return intervals, excluded
}
