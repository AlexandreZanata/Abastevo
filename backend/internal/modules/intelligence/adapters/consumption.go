package adapters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	consumptionVersion  = "fuel-consumption-v1"
	consumptionVehicles = 50
	consumptionSpans    = 100
	consumptionMonths   = 36
)

// approvedFuelMonths sums the reviewed costs that the indicators also use.
const approvedFuelMonths = `SELECT to_char(reporting_day::date,'YYYY-MM'),SUM(company_centavos)::bigint,COUNT(*)
 FROM (` + intelligence.ReviewedCosts + `) costs
 WHERE category='FUEL' AND review_state='APPROVED' AND ($5::text='' OR asset_id=$5) GROUP BY 1`

// fuelEvent is where and when a measured fueling came from. Day is set only
// when an imported one has no hour.
type fuelEvent struct {
	at          time.Time
	day, batch  string
	line        int32
	submicrosec int16
}

// Consumption reads the spans from the current fuelings, reviews and readings
// each time, so a correction can never leave an old figure behind.
func (s *Store) Consumption(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, q app.ConsumptionQuery) (app.ConsumptionView, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.KpiPolicy(), false, func(tx pgx.Tx) (app.ConsumptionView, error) {
		out := app.ConsumptionView{MethodVersion: consumptionVersion, Vehicles: []app.ConsumptionVehicle{}, Spans: []app.ConsumptionSpanView{}, Months: []app.ConsumptionMonth{}}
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
		if q.Cursor == "" {
			if out.Months, out.OlderMonths, err = fuelMonths(ctx, tx, queries, org, q.AssetID, w); err != nil {
				return out, err
			}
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
		when, hourMeter := make(map[string]fuelEvent, len(rows)), map[string]bool{}
		for _, r := range rows {
			if !r.EnteredTank {
				continue
			}
			when[r.ID] = fuelEvent{at: r.OccurredAt.Time, submicrosec: r.OccurredSubmicro}
			if r.SegmentID != "" {
				hourMeter[r.AssetID] = r.HourMeter
			}
			events = append(events, intel.FuelMeasurement{ID: r.ID, AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID, HourMeter: r.HourMeter,
				Approved: r.State == "APPROVED", Refused: r.State == "REJECTED" || r.State == "VOIDED", Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible,
				Full: r.Fill == "FULL", Timed: true, Day: r.ReportingDay, InPeriod: w.contains(r.ReportingDay),
				Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos, Tank: int(r.TankNumber)})
		}
		imported, err := queries.ImportedFuelMeasurements(ctx, intelligence.ImportedFuelMeasurementsParams{OrgID: org, AssetIds: ids})
		if err != nil {
			return out, err
		}
		for _, r := range imported {
			event := fuelEvent{at: r.OccurredAt.Time, batch: r.ImportID, line: r.LineNumber}
			if !r.Timed {
				event.day = r.Day
			}
			id := r.ImportID + ":" + strconv.Itoa(int(r.LineNumber))
			when[id] = event
			if _, known := hourMeter[r.AssetID]; !known && r.SegmentID != "" {
				hourMeter[r.AssetID] = r.HourMeter
			}
			events = append(events, intel.FuelMeasurement{ID: id, AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID, HourMeter: r.HourMeter,
				Imported: true, Timed: r.Timed, Day: r.Day, Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: true, Full: r.Fill == "FULL", InPeriod: w.contains(r.Day),
				Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos})
		}
		if len(imported) > 0 {
			slices.SortStableFunc(events, func(a, b intel.FuelMeasurement) int {
				x, y := when[a.ID], when[b.ID]
				return cmp.Or(strings.Compare(a.AssetID, b.AssetID), x.at.Compare(y.at), cmp.Compare(x.submicrosec, y.submicrosec), strings.Compare(a.ID, b.ID))
			})
			intel.OrderImportedDays(events)
		}
		if err := tankGroups(ctx, queries, org, events); err != nil {
			return out, err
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
			if tail.Reason == intel.ReasonTankGroupNotAnchored {
				vehicle.Waiting.Reason, vehicle.Waiting.ReasonDetail = string(intel.ReasonNoFullTank), string(tail.Reason)
			}
			if vehicle.Totals == nil {
				vehicle.Totals = []app.ConsumptionTotal{}
			}
			if opened, ok := when[tail.OpenedBy]; ok {
				vehicle.Waiting.Since, vehicle.Waiting.SinceDay = &opened.at, opened.day
			}
			out.Vehicles = append(out.Vehicles, vehicle)
		}
		if q.AssetID != "" {
			out.Spans = consumptionSpanViews(spans, when)
			if err := allocateConsumptionToTrips(ctx, queries, org, q.AssetID, out.Spans); err != nil {
				return out, err
			}
		}
		return out, nil
	})
}

const (
	tripAllocatedLabel = "alocado"
	tripAllocated      = "ALLOCATED"
	tripInsufficient   = "INSUFFICIENT_DATA"
)

// allocateConsumptionToTrips adds BR-FUEL-037 attributions to each computed
// span of one asset. Imported spans and spans without exact instants are not
// allocated. Touching trips are attributed by the largest-remainder rule
// (BR-MONEY-007) and missing evidence keeps every touching trip insufficient.
func allocateConsumptionToTrips(ctx context.Context, queries *intelligence.Queries, org, asset string, views []app.ConsumptionSpanView) error {
	var start, end time.Time
	for _, v := range views {
		if v.Imported || v.OpenedAt.IsZero() || v.ClosedAt.IsZero() {
			continue
		}
		if start.IsZero() || v.OpenedAt.Before(start) {
			start = v.OpenedAt
		}
		if end.IsZero() || v.ClosedAt.After(end) {
			end = v.ClosedAt
		}
	}
	if start.IsZero() || !end.After(start) {
		return nil
	}
	rows, err := queries.ConsumptionAssetTrips(ctx, intelligence.ConsumptionAssetTripsParams{OrgID: org, AssetID: asset,
		WindowStart: pgtype.Timestamptz{Time: start, Valid: true}, WindowEnd: pgtype.Timestamptz{Time: end, Valid: true}})
	if err != nil {
		return err
	}
	applyTripAllocations(views, rows)
	return nil
}

func applyTripAllocations(views []app.ConsumptionSpanView, trips []intelligence.ConsumptionAssetTripsRow) {
	for i := range views {
		v := &views[i]
		if v.Imported || v.OpenedAt.IsZero() || v.ClosedAt.IsZero() {
			continue
		}
		var touching []intelligence.ConsumptionAssetTripsRow
		for _, t := range trips {
			if t.StartedAt.Time.Before(v.ClosedAt) && t.FinishedAt.Time.After(v.OpenedAt) {
				touching = append(touching, t)
			}
		}
		if len(touching) == 0 {
			continue
		}
		if v.Reason != "" {
			for _, t := range touching {
				v.TripAllocations = append(v.TripAllocations, app.ConsumptionTripAllocation{TripID: t.TripID, Status: tripInsufficient, Reason: v.Reason})
			}
			continue
		}
		expected := "ODOMETER"
		if v.Basis == "HOURS" {
			expected = "HOUR_METER"
		}
		shares := make([]intel.TripShareInput, 0, len(touching))
		usages := make([]int64, len(touching))
		reasons := make([]string, len(touching))
		var totalUsage int64
		failed := false
		for ti, t := range touching {
			reason := ""
			if t.MeterKind != expected {
				reason = "METHOD_UNSUPPORTED"
			} else if !t.ReadingsValid || t.EndValue <= t.StartValue {
				reason = "READING_MISSING"
			}
			if reason != "" {
				failed = true
				reasons[ti] = reason
				continue
			}
			usages[ti] = t.EndValue - t.StartValue
			totalUsage += usages[ti]
			shares = append(shares, intel.TripShareInput{TripID: t.TripID, DistanceM: usages[ti]})
		}
		if !failed && totalUsage > v.Usage {
			failed = true
			for ti := range touching {
				reasons[ti] = "METHOD_UNSUPPORTED"
			}
		}
		if failed {
			for ti, t := range touching {
				reason := reasons[ti]
				if reason == "" {
					reason = "READING_MISSING"
				}
				v.TripAllocations = append(v.TripAllocations, app.ConsumptionTripAllocation{TripID: t.TripID, Status: tripInsufficient, Reason: reason})
			}
			continue
		}
		parts, unassigned, err := intel.AllocateIntervalToTrips(v.QuantityMilli, v.CostCentavos, v.Usage, shares)
		if err != nil {
			for _, t := range touching {
				v.TripAllocations = append(v.TripAllocations, app.ConsumptionTripAllocation{TripID: t.TripID, Status: tripInsufficient, Reason: "METHOD_UNSUPPORTED"})
			}
			continue
		}
		for pi, part := range parts {
			if part.TripID == "UNASSIGNED" {
				continue
			}
			v.TripAllocations = append(v.TripAllocations, app.ConsumptionTripAllocation{TripID: part.TripID, Label: tripAllocatedLabel, Status: tripAllocated,
				Usage: usages[pi], QuantityMilli: part.QuantityMilli, CostCentavos: part.CostCentavos})
		}
		if unassigned.TripID == "UNASSIGNED" && v.Usage-totalUsage > 0 {
			v.UnassignedAllocation = &app.ConsumptionTripAllocation{Label: tripAllocatedLabel, Status: tripAllocated,
				Usage: v.Usage - totalUsage, QuantityMilli: unassigned.QuantityMilli, CostCentavos: unassigned.CostCentavos}
		}
	}
}

func consumptionBasis(hours bool) string {
	if hours {
		return "HOURS"
	}
	return "DISTANCE"
}

// consumptionTotals sums usage and quantity per vehicle, product and basis, with
// imported history always apart.
func consumptionTotals(spans []intel.ConsumptionSpan) map[string][]app.ConsumptionTotal {
	out := map[string][]app.ConsumptionTotal{}
	for _, v := range spans {
		list, basis := out[v.AssetID], consumptionBasis(v.HourMeter)
		i := slices.IndexFunc(list, func(t app.ConsumptionTotal) bool {
			return t.Product == v.Product && t.Basis == basis && t.Imported == v.Imported
		})
		if i < 0 {
			i, list = len(list), append(list, app.ConsumptionTotal{Product: v.Product, Basis: basis, Imported: v.Imported})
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
func consumptionSpanViews(spans []intel.ConsumptionSpan, when map[string]fuelEvent) []app.ConsumptionSpanView {
	out := make([]app.ConsumptionSpanView, 0, len(spans))
	for _, v := range spans {
		opened, closed, record := when[v.OpenedBy], when[v.ClosedBy], v.ClosedBy
		if closed.batch != "" {
			record = ""
		}
		out = append(out, app.ConsumptionSpanView{Basis: consumptionBasis(v.HourMeter), Product: v.Product, OpenedAt: opened.at, ClosedAt: closed.at, ClosedBy: record,
			Imported: v.Imported, OpenedDay: opened.day, ClosedDay: closed.day, ClosedByImport: closed.batch, ClosedByLine: closed.line,
			OpeningReading: v.OpeningReading, ClosingReading: v.ClosingReading, Usage: v.Usage, QuantityMilli: v.QuantityMilli, CostCentavos: v.CostCentavos,
			Fuelings: v.Fuelings, Reason: string(v.Reason)})
	}
	slices.SortStableFunc(out, func(a, b app.ConsumptionSpanView) int {
		if order := b.ClosedAt.Compare(a.ClosedAt); order != 0 {
			return order
		}
		return cmp.Or(strings.Compare(b.ClosedBy, a.ClosedBy), cmp.Compare(b.ClosingReading, a.ClosingReading))
	})
	return out[:min(len(out), consumptionSpans)]
}

// fuelMonths puts the approved fuel cost of each month beside the imported one.
func fuelMonths(ctx context.Context, tx pgx.Tx, queries *intelligence.Queries, org, asset string, w costWindow) ([]app.ConsumptionMonth, bool, error) {
	months := map[string]app.ConsumptionMonth{}
	rows, err := tx.Query(ctx, approvedFuelMonths, org, nil, w.start, w.end, asset)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var m app.ConsumptionMonth
		if err := rows.Scan(&m.Month, &m.ApprovedCentavos, &m.ApprovedCount); err != nil {
			return nil, false, err
		}
		months[m.Month] = m
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	imported, err := queries.ImportedFuelMonths(ctx, intelligence.ImportedFuelMonthsParams{OrgID: org, AssetID: asset, FirstDay: w.start, LastDay: w.end})
	if err != nil {
		return nil, false, err
	}
	for _, r := range imported {
		m := months[r.Month]
		m.Month, m.ImportedCentavos, m.ImportedCount = r.Month, r.PaidCentavos, r.Fuelings
		months[r.Month] = m
	}
	newest := slices.SortedFunc(maps.Values(months), func(a, b app.ConsumptionMonth) int { return strings.Compare(b.Month, a.Month) })
	if newest == nil {
		newest = []app.ConsumptionMonth{}
	}
	return newest[:min(len(newest), consumptionMonths)], len(newest) > consumptionMonths, nil
}
