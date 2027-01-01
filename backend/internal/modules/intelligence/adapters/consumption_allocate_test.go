package adapters

import (
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/jackc/pgx/v5/pgtype"
)

func tripRow(id string, start, end time.Time, kind string, from, to int64, valid bool) intelligence.ConsumptionAssetTripsRow {
	return intelligence.ConsumptionAssetTripsRow{TripID: id, StartedAt: pgtype.Timestamptz{Time: start, Valid: true},
		FinishedAt: pgtype.Timestamptz{Time: end, Valid: true}, MeterKind: kind, StartValue: from, EndValue: to, ReadingsValid: valid}
}

// BR-FUEL-037: example E of the rule divides quantity and cost by largest
// remainder, labels every attribution "alocado" (never measured) and keeps the
// unassigned remainder as its own line.
func TestTripAllocationUsesLargestRemainderExampleE(t *testing.T) {
	opened := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	closed := opened.Add(2 * time.Hour)
	views := []app.ConsumptionSpanView{{Basis: "DISTANCE", OpenedAt: opened, ClosedAt: closed, Usage: 600000, QuantityMilli: 200000, CostCentavos: 132000}}
	trips := []intelligence.ConsumptionAssetTripsRow{
		tripRow("t1", opened.Add(10*time.Minute), opened.Add(40*time.Minute), "ODOMETER", 0, 250000, true),
		tripRow("t2", opened.Add(45*time.Minute), opened.Add(70*time.Minute), "ODOMETER", 0, 180000, true),
		tripRow("t3", opened.Add(80*time.Minute), opened.Add(100*time.Minute), "ODOMETER", 0, 160000, true),
		tripRow("outside", closed, closed.Add(time.Hour), "ODOMETER", 0, 50000, true),
	}
	applyTripAllocations(views, trips)
	if len(views[0].TripAllocations) != 3 || views[0].UnassignedAllocation == nil {
		t.Fatalf("allocations %+v", views[0])
	}
	want := []struct {
		id         string
		usage, qty int64
		cost       int64
	}{{"t1", 250000, 83334, 55000}, {"t2", 180000, 60000, 39600}, {"t3", 160000, 53333, 35200}}
	for i, w := range want {
		a := views[0].TripAllocations[i]
		if a.TripID != w.id || a.Status != "ALLOCATED" || a.Label != "alocado" || a.Usage != w.usage || a.QuantityMilli != w.qty || a.CostCentavos != w.cost {
			t.Errorf("part %d: %+v want %+v", i, a, w)
		}
		if a.Label == "medido" {
			t.Fatal("attribution labelled measured")
		}
	}
	rest := views[0].UnassignedAllocation
	if rest.TripID != "" || rest.Label != "alocado" || rest.Status != "ALLOCATED" || rest.Usage != 10000 || rest.QuantityMilli != 3333 || rest.CostCentavos != 2200 {
		t.Fatalf("unassigned %+v", rest)
	}
}

// A trip touching an insufficient interval carries that state, and a computed
// interval missing trip readings or with an overflowing sum stays insufficient.
func TestTripAllocationPropagatesInsufficientData(t *testing.T) {
	opened := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	closed := opened.Add(2 * time.Hour)
	views := []app.ConsumptionSpanView{
		{Basis: "DISTANCE", OpenedAt: opened, ClosedAt: closed, Reason: "READING_SUSPECT", Usage: 0, QuantityMilli: 0, CostCentavos: 0},
		{Basis: "DISTANCE", OpenedAt: opened, ClosedAt: closed, Usage: 100000, QuantityMilli: 10000, CostCentavos: 5000},
		{Basis: "DISTANCE", OpenedAt: opened, ClosedAt: closed, Usage: 100000, QuantityMilli: 10000, CostCentavos: 5000},
	}
	trips := []intelligence.ConsumptionAssetTripsRow{
		tripRow("a", opened.Add(time.Minute), opened.Add(10*time.Minute), "ODOMETER", 0, 40000, true),
		tripRow("b", opened.Add(11*time.Minute), opened.Add(20*time.Minute), "ODOMETER", 0, 40000, true),
	}
	// Span 1 reason covers both touching trips.
	applyTripAllocations(views[:1], trips)
	if len(views[0].TripAllocations) != 2 {
		t.Fatal("reason allocations", views[0].TripAllocations)
	}
	for _, a := range views[0].TripAllocations {
		if a.Status != "INSUFFICIENT_DATA" || a.Reason != "READING_SUSPECT" || a.Label != "" || a.Usage != 0 || a.QuantityMilli != 0 || a.CostCentavos != 0 {
			t.Fatal("insufficient reason", a)
		}
	}
	// Span 2: one trip without valid readings marks the touching set missing.
	bad := append([]intelligence.ConsumptionAssetTripsRow{}, trips...)
	bad[1].ReadingsValid = false
	applyTripAllocations(views[1:2], bad)
	for _, a := range views[1].TripAllocations {
		if a.Status != "INSUFFICIENT_DATA" || a.Reason != "READING_MISSING" {
			t.Fatal("missing reading", a)
		}
	}
	// Span 3: trips exceeding the interval usage cannot be attributed.
	heavy := append([]intelligence.ConsumptionAssetTripsRow{}, trips...)
	heavy[1].EndValue = 90000
	views[2].TripAllocations = nil
	applyTripAllocations(views[2:3], heavy)
	for _, a := range views[2].TripAllocations {
		if a.Status != "INSUFFICIENT_DATA" || a.Reason != "METHOD_UNSUPPORTED" {
			t.Fatal("overflow", a)
		}
	}
	// Wrong meter kind for the basis is unsupported.
	hours := []app.ConsumptionSpanView{{Basis: "HOURS", OpenedAt: opened, ClosedAt: closed, Usage: 3600, QuantityMilli: 10000, CostCentavos: 5000}}
	applyTripAllocations(hours, trips)
	if len(hours[0].TripAllocations) != 2 || hours[0].TripAllocations[0].Reason != "METHOD_UNSUPPORTED" {
		t.Fatal("unsupported method", hours[0].TripAllocations)
	}
	// Imported spans are never allocated.
	imported := []app.ConsumptionSpanView{{Basis: "DISTANCE", Imported: true, OpenedAt: opened, ClosedAt: closed, Usage: 100000, QuantityMilli: 10000, CostCentavos: 5000}}
	applyTripAllocations(imported, trips)
	if len(imported[0].TripAllocations) != 0 || imported[0].UnassignedAllocation != nil {
		t.Fatal("imported span received allocation", imported[0])
	}
}
