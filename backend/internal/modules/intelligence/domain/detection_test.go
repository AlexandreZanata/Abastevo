package domain

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

// FT-004 on the worked example of intelligence §10.9: six spans of 600 km and
// 175 L, then 500 km on 200 L.
func TestConsumptionOutliersFollowTheWorkedExample(t *testing.T) {
	span := func(id, asset string, metres, millilitres int64) RatioInterval {
		return RatioInterval{ClosedBy: id, AssetID: asset, Product: "DIESEL_S10", DistanceM: metres, QuantityMilli: millilitres}
	}
	var spans []RatioInterval
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		spans = append(spans, span(id, "truck", 600_000, 175_000))
	}
	got := ConsumptionOutliers(append(spans, span("g", "truck", 500_000, 200_000)), 20, DefaultMinSample)
	if len(got) != 1 || got[0].ClosedBy != "g" || got[0].Signal.Severity != SeverityMedium || got[0].BaselineUsage != 3_600_000 || got[0].BaselineFuel != 1_050_000 || got[0].BaselineSpans != 6 {
		t.Fatalf("worked example %+v", got)
	}
	if got := ConsumptionOutliers(append(spans, span("g", "truck", 500_000, 200_000)), 28, DefaultMinSample); len(got) != 0 {
		t.Fatalf("a wider threshold still raised %+v", got)
	}
	// Better than the pattern is a difference too, and beyond twice it is high.
	if got := ConsumptionOutliers(append(spans, span("g", "truck", 900_000, 175_000)), 20, DefaultMinSample); len(got) != 1 || got[0].Signal.Severity != SeverityHigh {
		t.Fatalf("improvement %+v", got)
	}
	// Two spans are no pattern, and another vehicle's spans never count.
	if got := ConsumptionOutliers([]RatioInterval{spans[0], spans[1], span("x", "van", 1, 175_000), span("g", "truck", 100_000, 200_000)}, 20, DefaultMinSample); len(got) != 0 {
		t.Fatalf("raised without a baseline %+v", got)
	}
	// Only the last six spans count, so an old pattern leaves the baseline: c to
	// f still meet it, g does not.
	old := append([]RatioInterval{span("old", "truck", 6_000_000, 175_000)}, spans...)
	if got := ConsumptionOutliers(append(old, span("g", "truck", 600_000, 175_000)), 20, DefaultMinSample); len(got) != 4 || got[3].ClosedBy != "f" {
		t.Fatalf("spans near the old pattern %+v", got)
	}
}

// BR-KPI-016: the company chooses from 2 to 10 closed intervals; fewer than
// that are no baseline, and a larger minimum reaches further back.
func TestConsumptionBaselineFollowsTheChosenMinimum(t *testing.T) {
	var spans []RatioInterval
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		spans = append(spans, RatioInterval{ClosedBy: id, AssetID: "truck", Product: "DIESEL_S10", DistanceM: 600_000, QuantityMilli: 175_000})
	}
	odd := RatioInterval{ClosedBy: "z", AssetID: "truck", Product: "DIESEL_S10", DistanceM: 300_000, QuantityMilli: 175_000}
	for _, c := range []struct{ before, minimum, baseline int }{{2, 2, 2}, {2, 3, 0}, {3, 3, 3}, {8, 3, 6}, {8, 8, 8}, {7, 8, 0}} {
		got := ConsumptionOutliers(append(slices.Clone(spans[:c.before]), odd), 20, c.minimum)
		if c.baseline == 0 {
			if len(got) != 0 {
				t.Error(c, "raised without a baseline", got)
			}
			continue
		}
		if len(got) != 1 || got[0].ClosedBy != "z" || got[0].BaselineSpans != c.baseline || len(got[0].Baseline) != c.baseline || got[0].Baseline[c.baseline-1] != spans[c.before-1].ClosedBy {
			t.Error(c, got)
		}
	}
	for minimum, want := range map[int]error{1: ErrThresholdOutOfRange, 2: nil, 10: nil, 11: ErrThresholdOutOfRange} {
		if limit, err := SampleLimit(minimum); !errors.Is(err, want) || limit.Value != int64(minimum) || limit.Min != 2 || limit.Max != 10 {
			t.Error(minimum, limit, err)
		}
	}
}

// FT-002 is HIGH only when a figure depended on the reading.
func TestSuspectReadingBreaksAClosedSpan(t *testing.T) {
	full := func(id, asset string, reading int64, valid bool) FuelMeasurement {
		return FuelMeasurement{ID: id, AssetID: asset, Product: "DIESEL_S10", Unit: "L", Segment: "s", Approved: true, Valid: valid, SingleTank: true, Compatible: true, Full: true, InPeriod: true, Reading: reading, Quantity: 1000, Cents: 1000}
	}
	got := SuspectReadingsInSpans([]FuelMeasurement{full("a", "truck", 100, true), full("b", "truck", 50, false), full("c", "truck", 300, true), full("d", "truck", 200, false),
		full("e", "van", 10, false), full("f", "van", 20, true)})
	// "d" waits for the next full tank, and nothing opened before "e".
	if !maps.Equal(got, map[string]bool{"b": true}) {
		t.Fatal(got)
	}
	signal := EvaluateFT002IncoherentMeter(true, 0, 0, 0, false)
	if signal.InvalidatingFigure(false).Severity != SeverityMedium || signal.InvalidatingFigure(true).Severity != SeverityHigh ||
		(FindingSignal{}).InvalidatingFigure(true).Severity != "" || EvaluateFT001Duplicate(1, 30, false).InvalidatingFigure(true).Severity != SeverityMedium {
		t.Fatal("severity")
	}
}

// BR-FIND-006: a confirmation says what happens next, and points at a record of
// the evidence.
func TestChooseFollowup(t *testing.T) {
	one, two := []string{"fueling:a"}, []string{"fueling:a", "fueling:b"}
	for _, c := range []struct {
		choice  FindingFollowup
		record  string
		records []string
		want    string
		err     error
	}{
		{FollowupNone, "", two, "", nil}, {FollowupNone, "fueling:a", two, "", ErrFollowupMissing}, {"", "", one, "", ErrFollowupMissing}, {"DELETE", "", one, "", ErrFollowupMissing},
		{FollowupAmend, "", one, "fueling:a", nil}, {FollowupVoid, "", nil, "", nil}, {FollowupAmend, "", two, "", ErrFollowupMissing},
		{FollowupVoid, "fueling:b", two, "fueling:b", nil}, {FollowupVoid, "fueling:c", two, "", ErrFollowupMissing}, {FollowupVoid, "fueling:c", nil, "", ErrFollowupMissing},
	} {
		if got, err := ChooseFollowup(c.choice, c.record, c.records); got != c.want || !errors.Is(err, c.err) {
			t.Error(c, got, err)
		}
	}
}
