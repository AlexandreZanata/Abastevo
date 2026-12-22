package adapters

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

const (
	consumptionVersion  = "fuel-consumption-v1"
	consumptionVehicles = 50
	consumptionSpans    = 100
)

// Consumption reads the spans from the current fuelings, reviews and readings
// each time, so a correction can never leave an old figure behind.
func (s *Store) Consumption(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, q app.ConsumptionQuery) (app.ConsumptionView, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.KpiPolicy(), false, func(tx pgx.Tx) (app.ConsumptionView, error) {
		out := app.ConsumptionView{MethodVersion: consumptionVersion, Vehicles: []app.ConsumptionVehicle{}, Spans: []app.ConsumptionSpanView{}}
		w := costWindow{start: q.PeriodStart, end: q.PeriodEnd}
		if err := w.validateDates(); err != nil {
			return out, err
		}
		if q.AssetID != "" && (!validUUID(q.AssetID) || q.Cursor != "") || q.Cursor != "" && !validUUID(q.Cursor) {
			return out, app.ErrInvalid
		}
		queries := intelligence.New(tx)
		vehicles, err := queries.ConsumptionVehicles(ctx, intelligence.ConsumptionVehiclesParams{OrgID: org, AssetID: q.AssetID, AfterID: q.Cursor, RowLimit: consumptionVehicles + 1})
		if err != nil {
			return out, err
		}
		if q.AssetID != "" && len(vehicles) == 0 {
			return out, app.ErrNotFound
		}
		if len(vehicles) > consumptionVehicles {
			vehicles = vehicles[:consumptionVehicles]
			out.NextCursor = &vehicles[consumptionVehicles-1].ID
		}
		if len(vehicles) == 0 {
			return out, nil
		}
		ids := make([]string, 0, len(vehicles))
		for _, v := range vehicles {
			ids = append(ids, v.ID)
		}
		rows, err := queries.FuelMeasurements(ctx, intelligence.FuelMeasurementsParams{OrgID: org, AssetIds: ids})
		if err != nil {
			return out, err
		}
		events := make([]intel.FuelMeasurement, 0, len(rows))
		when, hourMeter := make(map[string]time.Time, len(rows)), map[string]bool{}
		for _, r := range rows {
			if !r.EnteredTank {
				continue
			}
			when[r.ID] = r.OccurredAt.Time
			if r.SegmentID != "" {
				hourMeter[r.AssetID] = r.HourMeter
			}
			events = append(events, intel.FuelMeasurement{ID: r.ID, AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID, HourMeter: r.HourMeter,
				Approved: r.State == "APPROVED", Refused: r.State == "REJECTED" || r.State == "VOIDED", Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible,
				Full: r.Fill == "FULL", InPeriod: (w.start == "" || r.ReportingDay >= w.start) && (w.end == "" || r.ReportingDay <= w.end),
				Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos})
		}
		distance, byDistance := intel.ConsumptionSpans(events, false)
		hours, byHours := intel.ConsumptionSpans(events, true)
		spans := slices.DeleteFunc(append(distance, hours...), func(v intel.ConsumptionSpan) bool { return !v.InPeriod })
		totals := consumptionTotals(spans)
		for _, v := range vehicles {
			tail := byDistance[v.ID]
			if hourMeter[v.ID] {
				tail = byHours[v.ID]
			}
			vehicle := app.ConsumptionVehicle{AssetID: v.ID, Name: v.Name, Identifier: v.Identifier, Totals: totals[v.ID],
				Waiting: app.ConsumptionWaiting{Fuelings: tail.Fuelings, Reason: string(tail.Reason)}}
			if vehicle.Totals == nil {
				vehicle.Totals = []app.ConsumptionTotal{}
			}
			if at, ok := when[tail.OpenedBy]; ok {
				vehicle.Waiting.Since = &at
			}
			out.Vehicles = append(out.Vehicles, vehicle)
		}
		if q.AssetID != "" {
			out.Spans = consumptionSpanViews(spans, when)
		}
		return out, nil
	})
}

func consumptionBasis(hours bool) string {
	if hours {
		return "HOURS"
	}
	return "DISTANCE"
}

// consumptionTotals sums usage and quantity per vehicle, product and basis.
func consumptionTotals(spans []intel.ConsumptionSpan) map[string][]app.ConsumptionTotal {
	out := map[string][]app.ConsumptionTotal{}
	for _, v := range spans {
		list, basis := out[v.AssetID], consumptionBasis(v.HourMeter)
		i := slices.IndexFunc(list, func(t app.ConsumptionTotal) bool { return t.Product == v.Product && t.Basis == basis })
		if i < 0 {
			i, list = len(list), append(list, app.ConsumptionTotal{Product: v.Product, Basis: basis})
		}
		t := &list[i]
		if v.Reason != "" || t.Usage > math.MaxInt64-v.Usage || t.QuantityMilli > math.MaxInt64-v.QuantityMilli || t.CostCentavos > math.MaxInt64-v.CostCentavos {
			t.Insufficient++
		} else {
			t.Usage, t.QuantityMilli, t.CostCentavos, t.Spans = t.Usage+v.Usage, t.QuantityMilli+v.QuantityMilli, t.CostCentavos+v.CostCentavos, t.Spans+1
		}
		out[v.AssetID] = list
	}
	return out
}

// consumptionSpanViews returns the newest spans first.
func consumptionSpanViews(spans []intel.ConsumptionSpan, when map[string]time.Time) []app.ConsumptionSpanView {
	out := make([]app.ConsumptionSpanView, 0, len(spans))
	for _, v := range spans {
		out = append(out, app.ConsumptionSpanView{Basis: consumptionBasis(v.HourMeter), Product: v.Product, OpenedAt: when[v.OpenedBy], ClosedAt: when[v.ClosedBy], ClosedBy: v.ClosedBy,
			OpeningReading: v.OpeningReading, ClosingReading: v.ClosingReading, Usage: v.Usage, QuantityMilli: v.QuantityMilli, CostCentavos: v.CostCentavos,
			Fuelings: v.Fuelings, Reason: string(v.Reason)})
	}
	slices.SortStableFunc(out, func(a, b app.ConsumptionSpanView) int {
		if order := b.ClosedAt.Compare(a.ClosedAt); order != 0 {
			return order
		}
		return strings.Compare(b.ClosedBy, a.ClosedBy)
	})
	return out[:min(len(out), consumptionSpans)]
}
