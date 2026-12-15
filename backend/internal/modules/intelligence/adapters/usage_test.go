package adapters

import (
	"math"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestMeterWindowsDoNotBridgeReassignment(t *testing.T) {
	stamp := func(day int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Date(2026, 6, day, 12, 0, 0, 0, time.UTC), Valid: true}
	}
	sample := func(id string, period, day int, reading int64) intelligence.ObservedMeterWindowsRow {
		return intelligence.ObservedMeterWindowsRow{
			MeterID: "meter", MeterKind: string(meter.Odometer), SegmentID: "segment", SegmentKind: "INSTALLATION",
			OpenedAt: stamp(1), ReadingID: id, Reading: reading, UnitSince: stamp(period), OccurredAt: stamp(day), ReceivedAt: stamp(day),
		}
	}
	rows := []intelligence.ObservedMeterWindowsRow{sample("a", 1, 1, 0), sample("b", 1, 2, 100), sample("c", 6, 6, 5000), sample("d", 6, 7, 5010)}
	var assigned, total usageTotal
	if err := assigned.addAsset(rows, true); err != nil || assigned.value != 110 || assigned.windows != 2 {
		t.Fatal("distance outside the unit's periods was attributed to it", assigned, err)
	}
	if err := total.addAsset(rows, false); err != nil || total.value != 5010 || total.windows != 1 {
		t.Fatal("whole track was split for an asset-wide read", total, err)
	}
	var stationary usageTotal
	rows[1].Reading = 0
	if err := stationary.addAsset(rows[:3], true); err != nil || stationary.indicator(meter.Odometer).DisplayValue != "0" || stationary.excluded != 1 {
		t.Fatal("stationary usage conflated with a single observation", stationary, err)
	}
	maxed := usageTotal{value: math.MaxInt64}
	if err := maxed.addAsset(rows, true); err != app.ErrUnavailable || maxed.value != math.MaxInt64 {
		t.Fatal("overflow was not rejected", maxed, err)
	}
}
