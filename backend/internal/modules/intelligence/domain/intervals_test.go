package domain

import "testing"

func TestConsumptionRequiresConsecutiveFullEvidence(t *testing.T) {
	anchor := FuelMeasurement{AssetID: "asset-a", Product: "DIESEL_S10", Unit: "L", Segment: "seg-a", Approved: true, Valid: true, SingleTank: true, Compatible: true, Full: true, Reading: 100000, Quantity: 90000, Cents: 49000, InPeriod: true}
	partial := anchor
	partial.Full, partial.Reading, partial.Quantity, partial.Cents = false, 200000, 20000, 12000
	close := anchor
	close.Reading, close.Quantity, close.Cents = 400000, 30000, 18000
	first := anchor
	first.InPeriod = false
	intervals, excluded := ClosedIntervals([]FuelMeasurement{first, partial, close})
	if len(intervals) != 1 || excluded != 0 || intervals[0].QuantityMilli != 50000 || intervals[0].DistanceM != 300000 || intervals[0].CostCentavos != 30000 {
		t.Fatal("opening quantity counted or partial omitted")
	}
	if result := ComputeDistanceConsumption(intervals); result.KmPerUnit2DP != "6.00" {
		t.Fatal("distance ratio", result.KmPerUnit2DP)
	}
	for name, edit := range map[string]func(*FuelMeasurement){
		"mixed product":      func(m *FuelMeasurement) { m.Product = "ETHANOL" },
		"open review":        func(m *FuelMeasurement) { m.Approved = false },
		"missing or suspect": func(m *FuelMeasurement) { m.Valid = false },
		"multiple tanks":     func(m *FuelMeasurement) { m.SingleTank = false },
		"incompatible":       func(m *FuelMeasurement) { m.Compatible = false },
		"segment change":     func(m *FuelMeasurement) { m.Segment = "seg-b" },
		"reading regressed":  func(m *FuelMeasurement) { m.Reading = 100 },
		"shared usage":       func(m *FuelMeasurement) { m.Unit = "KWH" },
	} {
		t.Run(name, func(t *testing.T) {
			item := partial
			edit(&item)
			intervals, excluded := ClosedIntervals([]FuelMeasurement{anchor, item, close})
			if len(intervals) != 0 || excluded != 1 {
				t.Fatal("unproven quantity entered ratio")
			}
		})
	}
	foreign := close
	foreign.AssetID = "asset-b"
	if intervals, _ := ClosedIntervals([]FuelMeasurement{anchor, foreign}); len(intervals) != 0 {
		t.Fatal("two assets made one interval")
	}
	another := close
	another.Reading = 700000
	intervals, excluded = ClosedIntervals([]FuelMeasurement{anchor, close, another})
	if len(intervals) != 2 || excluded != 0 || intervals[1].DistanceM != 300000 {
		t.Fatal("next span did not start at the previous closing anchor")
	}
}

func TestDistanceCostRefusesOverflowAndSkipsEmptySamples(t *testing.T) {
	const max = 1<<63 - 1
	valid := RatioInterval{Product: "DIESEL_S10", DistanceM: 1000, QuantityMilli: 300, CostCentavos: 150}
	for _, events := range [][]RatioInterval{
		{{Product: valid.Product, DistanceM: 1, QuantityMilli: 1, CostCentavos: max}},
		{valid, {Product: valid.Product, DistanceM: max, QuantityMilli: 1, CostCentavos: 1}},
		{valid, {Product: valid.Product, DistanceM: 1, QuantityMilli: max, CostCentavos: 1}},
		{valid, {Product: valid.Product, DistanceM: 1, QuantityMilli: 1, CostCentavos: max}},
	} {
		if got := ComputeDistanceConsumption(events); got.Status != "INSUFFICIENT_DATA" || got.Reason != ReasonMethodUnsupported || got.KmPerUnit2DP != "" {
			t.Fatal("unrepresentable ratio reported as a valid value", got)
		}
	}
	if got := ComputeDistanceConsumption([]RatioInterval{{}, valid, {}}); got.Status != "COMPUTED" || got.SampleCount != 1 || !got.SmallSample {
		t.Fatal("invalid samples entered the evidence count", got)
	}
}

func TestClosedHourIntervalsKeepTimeAndDistanceSeparate(t *testing.T) {
	first := FuelMeasurement{AssetID: "machine", Product: "DIESEL_S10", Unit: "L", Segment: "hours", Approved: true, Valid: true, SingleTank: true, Compatible: true, Full: true, Reading: 7200, Quantity: 60000, Cents: 45000, HourMeter: true}
	partial := first
	partial.Reading, partial.Full, partial.Quantity, partial.Cents = 9000, false, 5000, 3245
	last := first
	last.Reading, last.InPeriod, last.Quantity, last.Cents = 14400, true, 15000, 9735
	events := []FuelMeasurement{first, partial, last}
	hours, excluded := ClosedHourIntervals(events)
	if len(hours) != 1 || excluded != 0 || hours[0].HourSeconds != 7200 || hours[0].DistanceM != 0 || hours[0].QuantityMilli != 20000 || hours[0].CostCentavos != 12980 {
		t.Fatal("invalid hour-meter interval", hours, excluded)
	}
	if got := ComputeHourConsumption(hours); got.Status != "COMPUTED" || got.LitresPerHour2DP != "10.00" || got.CentsPerHourRounded != 6490 {
		t.Fatal("hour consumption or cost", got)
	}
	if distance, _ := ClosedIntervals(events); len(distance) > 0 {
		t.Fatal("hours included in kilometres")
	}
	partial.HourMeter = false
	if v, n := ClosedHourIntervals([]FuelMeasurement{first, partial, last}); len(v) != 0 || n != 1 {
		t.Fatal("distance purchase silently skipped")
	}
	const max = 1<<63 - 1
	for _, v := range [][]RatioInterval{
		{{Product: first.Product, HourSeconds: 1, QuantityMilli: 1, CostCentavos: max}},
		{hours[0], {Product: "ETHANOL", HourSeconds: 600, QuantityMilli: 5000}},
		{hours[0], {Product: first.Product, HourSeconds: max, QuantityMilli: 1}},
	} {
		if got := ComputeHourConsumption(v); got.Status != "INSUFFICIENT_DATA" || got.Reason != ReasonMethodUnsupported {
			t.Fatal("unreliable hour ratio", got)
		}
	}
}
