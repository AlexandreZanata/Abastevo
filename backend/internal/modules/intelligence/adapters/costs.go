package adapters

import (
	"context"
	"math"
	"strconv"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/jackc/pgx/v5"
)

type expenseTotal struct {
	amount, pending, distanceCost, hourCost                   int64
	approvedCount, pendingCount, excludedCount, directPending int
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
 COUNT(*) FILTER(WHERE counted AND origin_kind IN ('FUELING','DIRECT') AND review_state IN ('SUBMITTED','IN_REVIEW')),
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
		if err := rows.Scan(&category, &value.amount, &value.pending, &value.approvedCount, &value.pendingCount, &value.excludedCount, &value.directPending, &value.distanceCost, &value.hourCost); err != nil {
			return nil, err
		}
		totals[category] = value
	}
	return totals, rows.Err()
}

func fuelIndicators(ctx context.Context, queries *intelligence.Queries, org string, w costWindow) ([]app.KPIValueView, error) {
	volume := app.KPIValueView{IndicatorID: "IND-002", NamePT: "Volume por produto", Status: "COMPUTED", Unit: "mL", Denominator: 1, MethodVersion: intel.KPIVersion}
	rows, err := queries.FuelMeasurements(ctx, intelligence.FuelMeasurementsParams{OrgID: org, AssetID: w.asset})
	if err != nil {
		return nil, err
	}
	var product string
	measurements := make([]intel.FuelMeasurement, 0, len(rows))
	for _, r := range rows {
		if !r.EnteredTank {
			continue
		}
		// Keep intervening purchases in other units visible to the
		// interval builder. A change of unit cannot silently remove fuel.
		inUnit := w.unit == "" || r.UnitID == w.unit
		inPeriod := inUnit && (w.start == "" || r.ReportingDay >= w.start) && (w.end == "" || r.ReportingDay <= w.end)
		approved := r.State == "APPROVED"
		if approved && inPeriod {
			if product == "" {
				product = r.Product
			}
			volume.ApprovedCount++
			if r.Product != product || r.Unit != "L" || r.Quantity <= 0 || volume.Numerator > math.MaxInt64-r.Quantity {
				volume.Status, volume.InsufficiencyReason = "INSUFFICIENT_DATA", string(intel.ReasonMethodUnsupported)
			} else if volume.Status == "COMPUTED" {
				volume.Numerator += r.Quantity
			}
		}
		measurements = append(measurements, intel.FuelMeasurement{AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID,
			HourMeter: r.HourMeter, Approved: approved && inUnit, Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible, Full: r.Fill == "FULL",
			InPeriod: inPeriod, Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos})
	}
	if volume.Status == "COMPUTED" {
		volume.DisplayValue = strconv.FormatInt(volume.Numerator, 10)
	} else {
		volume.Numerator = 0
	}
	intervals, excluded := intel.ClosedIntervals(measurements)
	values := append([]app.KPIValueView{volume}, consumptionValues(intel.ComputeDistanceConsumption(intervals), excluded, false)...)
	hours, omitted := intel.ClosedHourIntervals(measurements)
	return append(values, consumptionValues(intel.ComputeHourConsumption(hours), omitted, true)...), nil
}
