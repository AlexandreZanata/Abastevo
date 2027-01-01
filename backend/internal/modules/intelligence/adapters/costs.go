package adapters

import (
	"context"
	"slices"
	"strconv"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/jackc/pgx/v5"
)

type expenseTotal struct {
	amount, pending, distanceCost, hourCost    int64
	approvedCount, pendingCount, excludedCount int
}

func (s expenseTotal) value(id, name string, includePending bool) app.KPIValueView {
	if includePending {
		name += " (inclui pendentes)"
	}
	return app.KPIValueView{IndicatorID: id, NamePT: name, Status: "COMPUTED", DisplayValue: strconv.FormatInt(s.amount, 10), Unit: "centavos",
		Numerator: s.amount, Denominator: 1, ApprovedCount: s.approvedCount, PendingCount: s.pendingCount, ExcludedCount: s.excludedCount,
		PendingCentavos: strconv.FormatInt(s.pending, 10), MethodVersion: intel.KPIVersion}
}

// ReviewedCosts is the same sqlc statement used for the streamed CSV.
// Aggregate directly in PostgreSQL and bound the response by category. A cost
// divided among vehicles gives one row per part (B-BR-EMP-802): the parts add
// up to the cost, and it is still counted once, by its first part or by the
// only one of the vehicle asked for.
const summarizedCosts = `SELECT COALESCE(category,'ALL'),
 COALESCE(SUM(amount) FILTER(WHERE review_state='APPROVED' OR ($5::boolean AND review_state IN ('SUBMITTED','IN_REVIEW'))),0),
 COALESCE(SUM(amount) FILTER(WHERE review_state IN ('SUBMITTED','IN_REVIEW')),0),
 COUNT(*) FILTER(WHERE counted AND review_state='APPROVED'),
 COUNT(*) FILTER(WHERE counted AND review_state IN ('SUBMITTED','IN_REVIEW')),
 COUNT(*) FILTER(WHERE counted AND review_state NOT IN ('APPROVED','SUBMITTED','IN_REVIEW')),
 COALESCE(SUM(amount) FILTER(WHERE review_state='APPROVED' AND d.asset IS NOT NULL),0),
 COALESCE(SUM(amount) FILTER(WHERE review_state='APPROVED' AND h.asset IS NOT NULL),0)
 FROM (SELECT c.category,c.origin_kind,c.review_state,c.unit_id,c.occurred_at,c.occurred_submicro,
   COALESCE(p.asset_id,c.asset_id) AS asset_id,COALESCE(p.company_centavos,c.company_centavos) AS amount,COALESCE(p.line,1)=1 OR $6::text<>'' AS counted
  FROM (` + intelligence.ReviewedCosts + `) c LEFT JOIN (` + intelligence.CostParts + `) p ON c.origin_kind='DIRECT' AND p.id=c.id) costs
 LEFT JOIN jsonb_to_recordset(NULLIF($8::jsonb,'null'::jsonb)) AS d(asset text,first_at timestamptz,first_ns smallint,last_at timestamptz,last_ns smallint)
  ON d.asset=costs.asset_id AND (costs.occurred_at,costs.occurred_submicro)>=(d.first_at,d.first_ns)
  AND (costs.occurred_at,costs.occurred_submicro)<(d.last_at,d.last_ns)
 LEFT JOIN jsonb_to_recordset(NULLIF($9::jsonb,'null'::jsonb)) AS h(asset text,first_at timestamptz,first_ns smallint,last_at timestamptz,last_ns smallint)
  ON h.asset=costs.asset_id AND (costs.occurred_at,costs.occurred_submicro)>=(h.first_at,h.first_ns)
  AND (costs.occurred_at,costs.occurred_submicro)<(h.last_at,h.last_ns)
 WHERE ($6::text='' OR asset_id=$6) AND ($7::text='' OR unit_id=$7)
 GROUP BY GROUPING SETS ((category),())`

type costWindow struct {
	start, end, asset, unit string
}

func (w costWindow) contains(day string) bool {
	return (w.start == "" || day >= w.start) && (w.end == "" || day <= w.end)
}

func (w costWindow) validateDates() error {
	start, end := w.start, w.end
	for _, day := range []string{start, end} {
		if day != "" {
			parsed, err := time.Parse(time.DateOnly, day)
			if err != nil || parsed.Year() < 1 || parsed.Format(time.DateOnly) != day {
				return app.ErrInvalid
			}
		}
	}
	if end != "" && start > end {
		return app.ErrInvalid
	}
	return nil
}

// before is the window of the same number of days that ends right before this
// one starts. It needs both ends.
func (w costWindow) before() (costWindow, error) {
	start, err := time.Parse(time.DateOnly, w.start)
	if err != nil {
		return w, app.ErrInvalid
	}
	end, err := time.Parse(time.DateOnly, w.end)
	if err != nil {
		return w, app.ErrInvalid
	}
	days := int(end.Sub(start).Hours()/24) + 1
	w.start, w.end = start.AddDate(0, 0, -days).Format(time.DateOnly), start.AddDate(0, 0, -1).Format(time.DateOnly)
	return w, w.validateDates()
}

func resolveWindow(ctx context.Context, queries *intelligence.Queries, org string, q app.KPIOverviewQuery) (costWindow, error) {
	w := costWindow{start: q.PeriodStart, end: q.PeriodEnd}
	if err := w.validateDates(); err != nil {
		return w, err
	}
	switch q.Dimension {
	case "ORG":
		if q.DimensionID != "" {
			return w, app.ErrInvalid
		}
		return w, nil
	case "UNIT":
		w.unit = q.DimensionID
	case "ASSET":
		w.asset = q.DimensionID
	default:
		return w, app.ErrInvalid
	}
	if !validUUID(q.DimensionID) {
		return w, app.ErrInvalid
	}
	found, err := queries.KnownKPIDimension(ctx, intelligence.KnownKPIDimensionParams{OrgID: org, Dimension: q.Dimension, DimensionID: q.DimensionID})
	if err != nil {
		return w, err
	}
	if !found {
		return w, app.ErrNotFound
	}
	return w, nil
}

func costTotals(ctx context.Context, tx pgx.Tx, org string, cutoff *time.Time, w costWindow, includePending bool, usage observedUsage) (map[string]expenseTotal, error) {
	if err := w.validateDates(); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, summarizedCosts, org, cutoff, w.start, w.end, includePending, w.asset, w.unit, usage.distance.ranges, usage.hours.ranges)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := map[string]expenseTotal{}
	for rows.Next() {
		var value expenseTotal
		var category string
		if err := rows.Scan(&category, &value.amount, &value.pending, &value.approvedCount, &value.pendingCount, &value.excludedCount, &value.distanceCost, &value.hourCost); err != nil {
			return nil, err
		}
		totals[category] = value
	}
	return totals, rows.Err()
}

// fuelIndicators gives the volume and the consumption of the scope. Each has
// one line per product; the value itself is filled only while there is one
// product to show, and never mixes two (BR-KPI-006).
func fuelIndicators(ctx context.Context, queries *intelligence.Queries, org string, w costWindow, rows []intelligence.FuelMeasurementsRow) ([]app.KPIValueView, error) {
	var purchases, fuels []intel.FuelPurchase
	measurements := make([]intel.FuelMeasurement, 0, len(rows))
	for _, r := range rows {
		if !r.EnteredTank {
			continue
		}
		// Keep intervening purchases in other units visible to the
		// interval builder. A change of unit cannot silently remove fuel.
		inUnit := w.unit == "" || r.UnitID == w.unit
		inPeriod := inUnit && w.contains(r.ReportingDay)
		approved := r.State == "APPROVED"
		additive := r.Product == additiveProduct
		if inPeriod {
			bought := intel.FuelPurchase{Product: r.Product, Unit: r.Unit, State: r.State, QuantityMilli: r.Quantity}
			purchases = append(purchases, bought)
			if !additive {
				fuels = append(fuels, bought)
			}
		}
		if additive {
			continue
		}
		measurements = append(measurements, intel.FuelMeasurement{AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID,
			HourMeter: r.HourMeter, Approved: approved && inUnit, Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible, Full: r.Fill == "FULL",
			InPeriod: inPeriod, Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos, Tank: int(r.TankNumber)})
	}
	if err := tankGroups(ctx, queries, org, measurements); err != nil {
		return nil, err
	}
	values := []app.KPIValueView{volumeValue(purchases, fuels)}
	intervals, excluded := intel.ClosedIntervals(measurements)
	values = append(values, consumptionValues(intel.ComputeDistanceConsumption(intervals), excluded, false)...)
	hours, omitted := intel.ClosedHourIntervals(measurements)
	values = append(values, consumptionValues(intel.ComputeHourConsumption(hours), omitted, true)...)
	for _, byHours := range []bool{false, true} {
		for _, line := range intel.IntervalsByProduct(measurements, byHours) {
			addConsumptionLine(values, line, byHours)
		}
	}
	return values, nil
}

// tankGroups marks the fuelings of the vehicles whose tanks all take the same
// products: they are one group and not two energy sources (BR-FUEL-036).
func tankGroups(ctx context.Context, queries *intelligence.Queries, org string, events []intel.FuelMeasurement) error {
	if !slices.ContainsFunc(events, func(m intel.FuelMeasurement) bool { return !m.SingleTank }) {
		return nil
	}
	rows, err := queries.FuelTankGroups(ctx, org)
	if err != nil {
		return err
	}
	groups := make(map[string][]int32, len(rows))
	for _, r := range rows {
		groups[r.AssetID] = r.Tanks
	}
	for i := range events {
		m := &events[i]
		tanks := groups[m.AssetID]
		if len(tanks) == 0 {
			continue
		}
		m.SingleTank, m.TankGroup = true, len(tanks)
		if !slices.Contains(tanks, int32(m.Tank)) {
			m.Tank = 0
		}
	}
	return nil
}

// labelSmallSamples marks every rate with fewer observations than the company
// asks for: closed intervals, or stretches between two readings (BR-KPI-016).
func labelSmallSamples(values []app.KPIValueView, minimum int) {
	for i := range values {
		v := &values[i]
		switch v.IndicatorID {
		case "IND-003", "IND-004", "IND-005", "IND-006", "IND-007", "IND-009", "IND-010":
			v.SampleSmall = v.Status == "COMPUTED" && v.ApprovedCount < minimum
			for j := range v.Products {
				p := &v.Products[j]
				p.SampleSmall = p.Status == "COMPUTED" && p.ApprovedCount < minimum
			}
		}
	}
}

// everyFueling reads the fuelings of the scope whatever their day, because an
// interval may open before the period. Two periods share one read.
func everyFueling(ctx context.Context, queries *intelligence.Queries, org string, w costWindow) ([]intelligence.FuelMeasurementsRow, error) {
	return queries.FuelMeasurements(ctx, intelligence.FuelMeasurementsParams{OrgID: org, AssetID: w.asset, Additives: true})
}

// periodValues are the indicators of the records dated inside the window.
func periodValues(ctx context.Context, tx pgx.Tx, queries *intelligence.Queries, org string, w costWindow, includePending bool, fuelings []intelligence.FuelMeasurementsRow) ([]app.KPIValueView, error) {
	usage, err := readObservedUsage(ctx, queries, org, w)
	if err != nil {
		return nil, err
	}
	totals, err := costTotals(ctx, tx, org, nil, w, includePending, usage)
	if err != nil {
		return nil, err
	}
	fuel, err := fuelIndicators(ctx, queries, org, w, fuelings)
	if err != nil {
		return nil, err
	}
	rates := usage.indicators(totals["ALL"])
	if err := leftOut(ctx, queries, org, w, usage, &rates[2], &rates[3]); err != nil {
		return nil, err
	}
	values := []app.KPIValueView{
		totals["FUEL"].value("IND-001", "Gasto com combustível", includePending),
		totals["ALL"].value("IND-008", "Custo operacional total", includePending),
		totals["MAINTENANCE"].value("IND-011", "Custo de manutenção", includePending),
	}
	minimum, err := queries.MinimumSample(ctx, org)
	if err != nil {
		return nil, err
	}
	fuel = append(fuel, rates...)
	labelSmallSamples(fuel, int(minimum))
	return append(values, fuel...), nil
}
