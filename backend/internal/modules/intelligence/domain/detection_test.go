package domain

import "testing"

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
	got := ConsumptionOutliers(append(spans, span("g", "truck", 500_000, 200_000)), 20)
	if len(got) != 1 || got[0].ClosedBy != "g" || got[0].Signal.Severity != SeverityMedium || got[0].BaselineUsage != 3_600_000 || got[0].BaselineFuel != 1_050_000 || got[0].BaselineSpans != 6 {
		t.Fatalf("worked example %+v", got)
	}
	if got := ConsumptionOutliers(append(spans, span("g", "truck", 500_000, 200_000)), 28); len(got) != 0 {
		t.Fatalf("a wider threshold still raised %+v", got)
	}
	// Better than the pattern is a difference too, and beyond twice it is high.
	if got := ConsumptionOutliers(append(spans, span("g", "truck", 900_000, 175_000)), 20); len(got) != 1 || got[0].Signal.Severity != SeverityHigh {
		t.Fatalf("improvement %+v", got)
	}
	// Two spans are no pattern, and another vehicle's spans never count.
	if got := ConsumptionOutliers([]RatioInterval{spans[0], spans[1], span("x", "van", 1, 175_000), span("g", "truck", 100_000, 200_000)}, 20); len(got) != 0 {
		t.Fatalf("raised without a baseline %+v", got)
	}
	// Only the last six spans count, so an old pattern leaves the baseline: c to
	// f still meet it, g does not.
	old := append([]RatioInterval{span("old", "truck", 6_000_000, 175_000)}, spans...)
	if got := ConsumptionOutliers(append(old, span("g", "truck", 600_000, 175_000)), 20); len(got) != 4 || got[3].ClosedBy != "f" {
		t.Fatalf("spans near the old pattern %+v", got)
	}
}
