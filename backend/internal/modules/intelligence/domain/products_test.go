package domain

import (
	"maps"
	"math"
	"testing"
)

// BR-KPI-006, IND-002. Two products are two lines and never one sum; a unit that
// cannot be added to another has its own line too.
func TestVolumeIsOneLinePerProductAndUnit(t *testing.T) {
	got := VolumeByProduct([]FuelPurchase{
		{"ETHANOL", "L", "APPROVED", 30_000}, {"DIESEL_S10", "L", "APPROVED", 80_000}, {"DIESEL_S10", "L", "APPROVED", 20_500},
		{"DIESEL_S10", "L", "SUBMITTED", 9_000}, {"DIESEL_S10", "L", "IN_REVIEW", 9_000}, {"DIESEL_S10", "L", "RETURNED", 9_000},
		{"CNG", "M3", "APPROVED", 12_345}, {"ARLA_32", "L", "APPROVED", 10_000}, {"ELECTRICITY", "KWH", "VOIDED", 7_000},
		{"GASOLINE_REGULAR", "L", "APPROVED", math.MaxInt64}, {"GASOLINE_REGULAR", "L", "APPROVED", 1},
	})
	want := []ProductVolume{
		{Product: "ARLA_32", Unit: "L", QuantityMilli: 10_000, Approved: 1},
		{Product: "CNG", Unit: "M3", QuantityMilli: 12_345, Approved: 1},
		{Product: "DIESEL_S10", Unit: "L", QuantityMilli: 100_500, Approved: 2, Pending: 2, Excluded: map[string]int{"RETURNED": 1}},
		{Product: "ELECTRICITY", Unit: "KWH", Excluded: map[string]int{"VOIDED": 1}},
		{Product: "ETHANOL", Unit: "L", QuantityMilli: 30_000, Approved: 1},
		{Product: "GASOLINE_REGULAR", Unit: "L", Approved: 2, Exceeded: true},
	}
	if len(got) != len(want) {
		t.Fatalf("lines %+v", got)
	}
	for i, w := range want {
		g := got[i]
		if g.Product != w.Product || g.Unit != w.Unit || g.QuantityMilli != w.QuantityMilli || g.Approved != w.Approved || g.Pending != w.Pending || g.Exceeded != w.Exceeded || !maps.Equal(g.Excluded, w.Excluded) {
			t.Fatalf("line %d %+v, want %+v", i, g, w)
		}
	}
	if len(VolumeByProduct(nil)) != 0 {
		t.Fatal("a line without a purchase")
	}
}

// BR-KPI-004, BR-KPI-006. Each product has its own ratio of sums, and the
// intervals without a figure are counted by what they miss.
func TestConsumptionIsOneLinePerProduct(t *testing.T) {
	fill := func(asset, product string, reading, quantity int64) FuelMeasurement {
		return FuelMeasurement{AssetID: asset, Product: product, Unit: "L", Segment: asset, Approved: true, Valid: true, SingleTank: true, Compatible: true, Full: true,
			InPeriod: true, Reading: reading, Quantity: quantity, Cents: quantity / 10}
	}
	waiting := fill("van", "ETHANOL", 700_000, 50_000)
	waiting.Approved, waiting.Full = false, false
	events := []FuelMeasurement{
		fill("truck", "DIESEL_S10", 1_000_000, 90_000), fill("truck", "DIESEL_S10", 1_600_000, 200_000), fill("truck", "DIESEL_S10", 2_200_000, 100_000),
		fill("van", "ETHANOL", 100_000, 40_000), fill("van", "ETHANOL", 500_000, 40_000), waiting, fill("van", "ETHANOL", 900_000, 40_000),
	}
	lines := IntervalsByProduct(events, false)
	if len(lines) != 2 || lines[0].Product != "DIESEL_S10" || lines[1].Product != "ETHANOL" {
		t.Fatalf("lines %+v", lines)
	}
	if got := ComputeDistanceConsumption(lines[0].Intervals); got.KmPerUnit2DP != "4.00" || got.SampleCount != 2 || len(lines[0].Excluded) != 0 {
		t.Fatalf("diesel %+v", got)
	}
	if got := ComputeDistanceConsumption(lines[1].Intervals); got.KmPerUnit2DP != "10.00" || got.SampleCount != 1 || !maps.Equal(lines[1].Excluded, map[InsufficiencyReason]int{ReasonPendingReview: 1}) {
		t.Fatalf("ethanol %+v %v", got, lines[1].Excluded)
	}
	all, _ := ClosedIntervals(events)
	if got := ComputeDistanceConsumption(all); got.Status != "INSUFFICIENT_DATA" || got.KmPerUnit2DP != "" {
		t.Fatalf("combined efficiency %+v", got)
	}
	if len(IntervalsByProduct(events, true)) != 0 {
		t.Fatal("distance read as hours")
	}
	before := events[1]
	before.InPeriod = false
	if got := IntervalsByProduct([]FuelMeasurement{events[0], before}, false); len(got) != 1 || len(got[0].Intervals) != 0 || got[0].Unsupported {
		t.Fatalf("an interval that closed outside the period %+v", got)
	}
	gas := fill("bus", "CNG", 1_000, 50_000)
	gas.Unit = "M3"
	if got := IntervalsByProduct([]FuelMeasurement{gas}, false); len(got) != 1 || !got[0].Unsupported {
		t.Fatalf("a product without a method is silent %+v", got)
	}
}
