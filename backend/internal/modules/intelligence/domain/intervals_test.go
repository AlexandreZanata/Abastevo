package domain

import (
	"slices"
	"testing"
)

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

func TestConsumptionSpansNameTheMissingEvidence(t *testing.T) {
	fill := func(id string, reading int64, change func(*FuelMeasurement)) FuelMeasurement {
		m := FuelMeasurement{ID: id, AssetID: "a", Product: "DIESEL_S10", Unit: "L", Segment: "s", Approved: true, Valid: true,
			SingleTank: true, Compatible: true, Full: true, InPeriod: true, Reading: reading, Quantity: 50_000, Cents: 30_000}
		if change != nil {
			change(&m)
		}
		return m
	}
	partial := func(change func(*FuelMeasurement)) FuelMeasurement {
		return fill("middle", 200_000, func(m *FuelMeasurement) { m.Full = false; change(m) })
	}
	for want, middle := range map[InsufficiencyReason]FuelMeasurement{
		"":                       partial(func(*FuelMeasurement) {}),
		ReasonPendingReview:      partial(func(m *FuelMeasurement) { m.Approved = false }),
		ReasonDeclaredGap:        partial(func(m *FuelMeasurement) { m.Approved, m.Refused = false, true }),
		ReasonCNGUnsupported:     partial(func(m *FuelMeasurement) { m.Product, m.Unit = "CNG", "M3" }),
		ReasonMethodUnsupported:  partial(func(m *FuelMeasurement) { m.Unit = "KWH" }),
		ReasonSharedUsage:        partial(func(m *FuelMeasurement) { m.SingleTank = false }),
		ReasonProductNotAccepted: partial(func(m *FuelMeasurement) { m.Compatible = false }),
		ReasonReadingMissing:     partial(func(m *FuelMeasurement) { m.Segment, m.Valid, m.Reading = "", false, 0 }),
		ReasonReadingSuspect:     partial(func(m *FuelMeasurement) { m.Valid = false }),
		ReasonMeterChanged:       partial(func(m *FuelMeasurement) { m.Segment = "other" }),
		ReasonMixedProducts:      partial(func(m *FuelMeasurement) { m.Product = "ETHANOL" }),
		ReasonReadingOrder:       partial(func(m *FuelMeasurement) { m.Reading = 50_000 }),
	} {
		spans, tails := ConsumptionSpans([]FuelMeasurement{fill("first", 100_000, nil), middle, fill("last", 700_000, nil)}, false)
		if len(spans) != 1 || spans[0].Reason != want || spans[0].Fuelings != 2 || spans[0].OpenedBy != "first" || spans[0].ClosedBy != "last" {
			t.Fatalf("%q: %+v", want, spans)
		}
		measured := spans[0].Usage == 600_000 && spans[0].QuantityMilli == 100_000 && spans[0].CostCentavos == 60_000
		empty := spans[0].Usage == 0 && spans[0].QuantityMilli == 0 && spans[0].CostCentavos == 0
		if want == "" && !measured || want != "" && !empty {
			t.Fatalf("%q: figures %+v", want, spans[0])
		}
		// The next full tank starts a clean span whatever broke this one.
		if tails["a"] != (ConsumptionTail{OpenedBy: "last"}) {
			t.Fatalf("%q: tail %+v", want, tails["a"])
		}
	}
}

// BR-FUEL-036: several tanks for one product are one full tank only when every
// one of them is full at the same reading.
func TestTankGroupAnchorsWhenEveryTankIsFullAtOneReading(t *testing.T) {
	fill := func(id string, tank int, reading int64, full bool) FuelMeasurement {
		return FuelMeasurement{ID: id, AssetID: "a", Product: "DIESEL_S10", Unit: "L", Segment: "s", Approved: true, Valid: true, SingleTank: true,
			TankGroup: 2, Tank: tank, Compatible: true, Full: full, InPeriod: true, Reading: reading, Quantity: 50_000, Cents: 30_000}
	}
	pending := fill("b", 2, 100_000, true)
	pending.Approved = false
	otherMeter := fill("b", 2, 100_000, true)
	otherMeter.Segment = "other"
	for name, c := range map[string]struct {
		events []FuelMeasurement
		spans  []ConsumptionSpan
		tail   ConsumptionTail
	}{
		"both tanks at both ends": {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 2, 100_000, true), fill("c", 1, 300_000, false), fill("d", 2, 700_000, true), fill("e", 1, 700_000, true)},
			[]ConsumptionSpan{{AssetID: "a", Product: "DIESEL_S10", OpenedBy: "b", ClosedBy: "e", InPeriod: true, OpeningReading: 100_000, ClosingReading: 700_000, Usage: 600_000, QuantityMilli: 150_000, CostCentavos: 90_000, Fuelings: 3}},
			ConsumptionTail{OpenedBy: "e"}},
		"one tank alone is partial": {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 2, 100_000, true), fill("c", 1, 300_000, true), fill("d", 2, 400_000, true)},
			nil, ConsumptionTail{OpenedBy: "b", Fuelings: 2}},
		"full at different readings":   {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 2, 100_001, true)}, nil, ConsumptionTail{Reason: ReasonTankGroupNotAnchored, Fuelings: 2}},
		"the same tank twice":          {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 1, 100_000, true)}, nil, ConsumptionTail{Reason: ReasonTankGroupNotAnchored, Fuelings: 2}},
		"a tank that nobody named":     {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 0, 100_000, true)}, nil, ConsumptionTail{Reason: ReasonTankGroupNotAnchored, Fuelings: 2}},
		"another meter":                {[]FuelMeasurement{fill("a", 1, 100_000, true), otherMeter}, nil, ConsumptionTail{Reason: ReasonTankGroupNotAnchored, Fuelings: 2}},
		"the second waits for review":  {[]FuelMeasurement{fill("a", 1, 100_000, true), pending}, nil, ConsumptionTail{Reason: ReasonPendingReview, Fuelings: 2}},
		"no tank was filled":           {[]FuelMeasurement{fill("a", 1, 100_000, false)}, nil, ConsumptionTail{Reason: ReasonNoFullTank, Fuelings: 1}},
		"more fuel at the same moment": {[]FuelMeasurement{fill("a", 1, 100_000, true), fill("b", 2, 100_000, true), fill("c", 1, 100_000, true)}, nil, ConsumptionTail{OpenedBy: "b", Fuelings: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			before := slices.Clone(c.events)
			spans, tails := ConsumptionSpans(c.events, false)
			if len(spans) != len(c.spans) || len(spans) > 0 && !slices.Equal(spans, c.spans) || tails["a"] != c.tail {
				t.Fatalf("%+v %+v", spans, tails["a"])
			}
			if !slices.Equal(before, c.events) {
				t.Fatal("the facts were changed")
			}
		})
	}
}

func TestConsumptionTailsExplainWhatIsMissing(t *testing.T) {
	m := FuelMeasurement{ID: "one", AssetID: "a", Product: "DIESEL_S10", Unit: "L", Segment: "s", Approved: true, Valid: true, SingleTank: true, Compatible: true, Reading: 10, Quantity: 1}
	never, waiting := m, m
	waiting.AssetID, waiting.Full, waiting.Approved = "b", true, false
	open, after := m, m
	open.AssetID, open.Full = "c", true
	after.AssetID, after.ID, after.Reading = "c", "two", 20
	broken := after
	broken.ID, broken.Valid = "three", false
	spans, tails := ConsumptionSpans([]FuelMeasurement{never, waiting, open, after, broken}, false)
	if len(spans) != 0 || len(tails) != 3 || tails["a"] != (ConsumptionTail{Reason: ReasonNoFullTank, Fuelings: 1}) ||
		tails["b"] != (ConsumptionTail{Reason: ReasonPendingReview, Fuelings: 1}) ||
		tails["c"] != (ConsumptionTail{OpenedBy: "one", Reason: ReasonReadingSuspect, Fuelings: 2}) {
		t.Fatalf("%+v %+v", spans, tails)
	}
}

// B-BR-EMP-839: history is measured by the same rules and never mixed with
// what the company recorded.
func TestImportedConsumptionStaysApart(t *testing.T) {
	fill := func(id string, reading int64, imported bool) FuelMeasurement {
		return FuelMeasurement{ID: id, AssetID: "a", Product: "DIESEL_S10", Unit: "L", Segment: "s", Approved: !imported, Imported: imported, Valid: true,
			SingleTank: true, Compatible: true, Full: true, InPeriod: true, Reading: reading, Quantity: 50_000, Cents: 30_000}
	}
	spans, tails := ConsumptionSpans([]FuelMeasurement{fill("one", 100_000, true), fill("two", 600_000, true), fill("three", 900_000, false), fill("four", 1_400_000, false)}, false)
	if len(spans) != 3 || !spans[0].Imported || spans[0].Reason != "" || spans[0].Usage != 500_000 ||
		!spans[1].Imported || spans[1].Reason != ReasonImportedMix || spans[1].Usage != 0 || spans[2].Imported || spans[2].Reason != "" || spans[2].Usage != 500_000 {
		t.Fatalf("imported and recorded spans: %+v", spans)
	}
	if tails["a"] != (ConsumptionTail{OpenedBy: "four"}) {
		t.Fatalf("tail %+v", tails["a"])
	}
	// A record waiting for review says that the mix is what stays.
	waiting := fill("three", 900_000, false)
	waiting.Approved = false
	if spans, tails := ConsumptionSpans([]FuelMeasurement{fill("one", 100_000, true), waiting}, false); len(spans) != 0 || tails["a"].Reason != ReasonImportedMix {
		t.Fatalf("pending after history: %+v %+v", spans, tails)
	}
	// Imported history inside a recorded interval leaves it without a figure.
	partial := fill("middle", 300_000, true)
	partial.Full = false
	if spans, _ := ConsumptionSpans([]FuelMeasurement{fill("one", 100_000, false), partial, fill("two", 600_000, false)}, false); len(spans) != 1 || spans[0].Reason != ReasonImportedMix || !spans[0].Imported {
		t.Fatalf("history inside a recorded interval: %+v", spans)
	}
}

func TestOrderImportedDays(t *testing.T) {
	event := func(id, day string, reading int64, imported, timed bool) FuelMeasurement {
		return FuelMeasurement{ID: id, AssetID: "a", Segment: "s", Day: day, Imported: imported, Timed: timed, Valid: true, Reading: reading}
	}
	ids := func(events []FuelMeasurement) (order string) {
		for _, m := range events {
			order += m.ID
			if m.Unordered {
				order += "?"
			}
		}
		return order
	}
	missing, doubt, other, other2 := event("n", "2026-01-02", 0, true, false), event("d", "2026-01-02", 5, true, false), event("o", "2026-01-02", 25, true, false), event("p", "2026-01-02", 20, true, false)
	missing.Segment, missing.Valid, doubt.Valid, other.Segment, other2.AssetID = "", false, false, "t", "b"
	for want, events := range map[string][]FuelMeasurement{
		"xbay":  {event("x", "2026-01-01", 1, true, false), event("a", "2026-01-02", 20, true, false), event("b", "2026-01-02", 10, true, false), event("y", "2026-01-03", 30, true, false)},
		"ba":    {event("a", "2026-01-02", 20, true, true), event("b", "2026-01-02", 10, true, false)},
		"a?n?":  {event("a", "2026-01-02", 20, true, false), missing},
		"a?d?":  {event("a", "2026-01-02", 20, true, false), doubt},
		"a?o?":  {event("a", "2026-01-02", 20, true, false), other},
		"ap":    {event("a", "2026-01-02", 20, true, false), other2},
		"a?r?":  {event("a", "2026-01-02", 20, true, false), event("r", "2026-01-02", 30, false, true)},
		"tr":    {event("t", "2026-01-02", 20, true, true), event("r", "2026-01-02", 30, false, true)},
		"nx":    {missing, event("x", "2026-01-03", 1, true, false)},
		"rs":    {event("r", "2026-01-02", 30, false, true), event("s", "2026-01-02", 10, false, true)},
		"b?e?a": {event("b", "2026-01-02", 10, true, false), event("e", "2026-01-02", 10, true, false), event("a", "2026-01-04", 20, true, false)},
	} {
		OrderImportedDays(events)
		if got := ids(events); got != want {
			t.Errorf("order %s, want %s", got, want)
		}
	}
	unordered := event("one", "2026-01-02", 10, true, false)
	unordered.Unordered, unordered.Product, unordered.Unit, unordered.Quantity, unordered.SingleTank, unordered.Compatible = true, "DIESEL_S10", "L", 1, true, true
	if unordered.problem(false) != ReasonImportedOrder {
		t.Fatal("an unknown order has no reason of its own", unordered.problem(false))
	}
}
