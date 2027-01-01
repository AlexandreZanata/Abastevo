package adapters

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// additiveProduct enters a tank of its own: it is bought by volume and is
// never fuel of a consumption.
const additiveProduct = "ARLA_32"

// volumeUnits are the thousandths in which each unit is stored.
var volumeUnits = map[string]string{"L": "mL", "M3": "milli_m3", "KWH": "Wh"}

// volumeValue is IND-002. The value keeps the volume of the only fuel of the
// scope, as before; the lines have every product, the additive among them.
func volumeValue(purchases, fuels []intel.FuelPurchase) app.KPIValueView {
	value := app.KPIValueView{IndicatorID: "IND-002", NamePT: "Volume por produto", Status: "COMPUTED", Unit: "mL", Denominator: 1, MethodVersion: intel.KPIVersion}
	var bought int
	for _, line := range intel.VolumeByProduct(fuels) {
		if line.Approved == 0 {
			continue
		}
		bought++
		value.ApprovedCount += line.Approved
		if bought > 1 || line.Unit != "L" || line.Exceeded {
			value.Status, value.InsufficiencyReason = "INSUFFICIENT_DATA", string(intel.ReasonMethodUnsupported)
		}
		value.Numerator = line.QuantityMilli
	}
	if value.Status == "COMPUTED" {
		value.DisplayValue = strconv.FormatInt(value.Numerator, 10)
	} else {
		value.Numerator = 0
	}
	for _, line := range intel.VolumeByProduct(purchases) {
		view := app.KPIProductView{Product: line.Product, Unit: volumeUnits[line.Unit], Status: "COMPUTED", Numerator: line.QuantityMilli, Denominator: 1,
			ApprovedCount: line.Approved, PendingCount: line.Pending, ExcludedBy: line.Excluded}
		for _, n := range line.Excluded {
			view.ExcludedCount += n
		}
		if line.Exceeded {
			view.Status, view.InsufficiencyReason, view.Denominator = "INSUFFICIENT_DATA", string(intel.ReasonMethodUnsupported), 0
		} else {
			view.DisplayValue = strconv.FormatInt(line.QuantityMilli, 10)
		}
		value.Products = append(value.Products, view)
	}
	return value
}

// addConsumptionLine puts one product in each indicator of its basis.
func addConsumptionLine(values []app.KPIValueView, line intel.ProductIntervals, hours bool) {
	var cons intel.ConsumptionSummary
	if hours {
		cons = intel.ComputeHourConsumption(line.Intervals)
	} else {
		cons = intel.ComputeDistanceConsumption(line.Intervals)
	}
	if line.Unsupported && len(line.Intervals) == 0 {
		cons.Reason = intel.ReasonMethodUnsupported
	}
	excluded, by := 0, map[string]int{}
	for reason, n := range line.Excluded {
		excluded, by[string(reason)] = excluded+n, n
	}
	for _, v := range consumptionValues(cons, excluded, hours) {
		for i := range values {
			if values[i].IndicatorID == v.IndicatorID {
				values[i].Products = append(values[i].Products, app.KPIProductView{Product: line.Product, Unit: v.Unit, Status: v.Status, InsufficiencyReason: v.InsufficiencyReason,
					ValueRational: v.ValueRational, DisplayValue: v.DisplayValue, Numerator: v.Numerator, Denominator: v.Denominator,
					ApprovedCount: v.ApprovedCount, ExcludedCount: v.ExcludedCount, ExcludedBy: by, SampleSmall: v.SampleSmall})
			}
		}
	}
}

// waiting is a count divided into groups. A group of returned records is shown
// and not counted.
func waiting(id, name string, groups []app.KPIGroupView) app.KPIValueView {
	value := app.KPIValueView{IndicatorID: id, NamePT: name, Status: "COMPUTED", Unit: "count", Groups: groups, MethodVersion: intel.KPIVersion}
	for _, g := range groups {
		if g.Returned {
			continue
		}
		value.Numerator += g.Count
		if value.OldestSeconds == nil || g.OldestSeconds > *value.OldestSeconds {
			value.OldestSeconds = &g.OldestSeconds
		}
	}
	value.DisplayValue = strconv.FormatInt(value.Numerator, 10)
	return value
}

// withoutAccess is the answer for a count whose records the member does not
// read: it is omitted, and zero would be false.
func withoutAccess(id, name string) app.KPIValueView {
	return app.KPIValueView{IndicatorID: id, NamePT: name, Status: "INSUFFICIENT_DATA", InsufficiencyReason: string(intel.ReasonMethodUnsupported), Unit: "count", MethodVersion: intel.KPIVersion}
}

// heldTypes are the signed operations of the review queues that the member
// decides (IND-015), and never another operation of the same transport. A held
// correction or cancellation waits in the queue of the fuelings.
func heldTypes(p app.ActivationPermissions) []string {
	types := activationTypes(app.ActivationPermissions{Trips: p.Trips, Meters: p.Meters, Fuelings: p.Fuelings, Expenses: p.Expenses})
	if p.Fuelings {
		types = append(types, "fueling.correct", "fueling.cancel")
	}
	return types
}

// waitingValues are the queues of the company: records (IND-013), documents
// (IND-014), offline records (IND-015) and findings (IND-019). Each one counts
// only what the member reads, and is omitted without that permission.
func waitingValues(ctx context.Context, q *intelligence.Queries, org string, allowed app.ActivationPermissions) ([]app.KPIValueView, error) {
	records := withoutAccess("IND-013", "Registros aguardando revisão")
	if r := allowed.Records; r.Trips || r.Fuelings || r.Expenses || r.WorkOrders {
		rows, err := q.PendingRecords(ctx, intelligence.PendingRecordsParams{OrgID: org, Trips: r.Trips, Fuelings: r.Fuelings, Expenses: r.Expenses, WorkOrders: r.WorkOrders})
		if err != nil {
			return nil, err
		}
		var groups []app.KPIGroupView
		for _, row := range rows {
			groups = append(groups, app.KPIGroupView{Kind: row.Kind, Returned: row.Returned, Count: row.Records, OldestSeconds: row.OldestSeconds})
		}
		records = waiting(records.IndicatorID, records.NamePT, groups)
	}
	documents := withoutAccess("IND-014", "Documentos não conciliados")
	if allowed.Records.Documents {
		rows, err := q.UnreconciledDocuments(ctx, org)
		if err != nil {
			return nil, err
		}
		var groups []app.KPIGroupView
		for _, row := range rows {
			groups = append(groups, app.KPIGroupView{Kind: row.ReconciliationState, Count: row.Documents, OldestSeconds: row.OldestSeconds, TotalCentavos: row.TotalCentavos, MissingTotals: row.MissingTotals})
		}
		documents = waiting(documents.IndicatorID, documents.NamePT, groups)
	}
	held := withoutAccess("IND-015", "Envios offline aguardando decisão")
	if types := heldTypes(allowed); len(types) > 0 {
		rows, err := q.HeldOperations(ctx, intelligence.HeldOperationsParams{OrgID: org, VisibleTypes: types})
		if err != nil {
			return nil, err
		}
		var groups []app.KPIGroupView
		for _, row := range rows {
			groups = append(groups, app.KPIGroupView{Kind: row.Code, Count: row.Items, OldestSeconds: row.OldestSeconds})
		}
		held = waiting(held.IndicatorID, held.NamePT, groups)
	}
	findings := withoutAccess("IND-019", "Achados em aberto")
	if allowed.Records.Findings {
		rows, err := q.OpenFindings(ctx, org)
		if err != nil {
			return nil, err
		}
		var groups []app.KPIGroupView
		for _, row := range rows {
			groups = append(groups, app.KPIGroupView{Kind: row.FindingType, Severity: row.Severity, Count: row.Findings, OldestSeconds: row.OldestSeconds})
		}
		findings = waiting(findings.IndicatorID, findings.NamePT, groups)
	}
	return []app.KPIValueView{records, documents, held, findings}, nil
}

// The answer names this many vehicles that a ratio leaves out, in this many
// bytes, and counts all. The panel reads no answer above 64 KiB, and the other
// parts of the overview can take 50 of them.
const listedAssets, listedBytes = 50, 7 << 10

// leftOut lists the vehicles of the scope that the operating cost per
// kilometre or per hour does not cover, with what each one misses.
func leftOut(ctx context.Context, q *intelligence.Queries, org string, w costWindow, usage observedUsage, distance, hours *app.KPIValueView) error {
	missed := slices.AppendSeq(slices.Collect(maps.Keys(usage.distance.missed)), maps.Keys(usage.hours.missed))
	assets, err := q.MeasuredAssets(ctx, intelligence.MeasuredAssetsParams{OrgID: org, AssetID: w.asset, UnitID: w.unit, FirstDay: w.start, LastDay: w.end, Missed: missed})
	if err != nil {
		return err
	}
	for _, a := range assets {
		if a.ByDistance && !usage.distance.covers(a.ID) {
			leaveOut(distance, a, usage.distance.missing(a.ID, intel.ReasonNoDistanceBasis))
		}
		if a.ByHours && !usage.hours.covers(a.ID) {
			leaveOut(hours, a, usage.hours.missing(a.ID, intel.ReasonNoHourBasis))
		}
	}
	return nil
}

func leaveOut(v *app.KPIValueView, a intelligence.MeasuredAssetsRow, reason string) {
	v.LeftOutCount++
	if len(v.LeftOut) == listedAssets || len(v.LeftOut) < v.LeftOutCount-1 {
		return // The list is full: it keeps the first ones by name.
	}
	listed := append(v.LeftOut, app.KPIAssetView{AssetID: a.ID, Name: a.Name, Identifier: a.Identifier, Reason: reason})
	if raw, err := json.Marshal(listed); err == nil && len(raw) <= listedBytes {
		v.LeftOut = listed
	}
}

// figureBasis says what the figures cover and when they were computed.
func figureBasis(ctx context.Context, q *intelligence.Queries, org string, w costWindow) (*app.KPIBasisView, error) {
	row, err := q.FigureBasis(ctx, intelligence.FigureBasisParams{OrgID: org, UnitID: w.unit})
	if err != nil {
		return nil, err
	}
	return &app.KPIBasisView{PeriodStart: w.start, PeriodEnd: w.end, TimeZone: row.TimeZone, ComputedAt: row.ComputedAt.Time.UTC()}, nil
}
