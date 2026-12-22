package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// maxDetected bounds what one run asks about one type. A type that reached it
// supersedes nothing, because the run did not see every record.
const maxDetected = 500

// maxDetectionWindow bounds one run: a year and the days around it.
const maxDetectionWindow = 400 * 24 * time.Hour

// detection is one run over [from, to). Untracked signals carry no instant and
// leave only when a person asks for a new run.
type detection struct {
	org, run, operation, member string
	from, to                    time.Time
	untracked                   bool
}

type detected struct {
	signal                      intel.FindingSignal
	subject                     string
	asset, unit, centre, author string
	at                          time.Time
	evidence                    map[string]any
}

func at(v time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: v, Valid: true} }
func instant(v time.Time) string        { return v.UTC().Format(time.RFC3339Nano) }

// detectTx evaluates the enabled types over the accepted records of the window
// (B-BR-EMP-661..663), raises each new difference once and supersedes the open
// ones that no record supports any more. The reads come first: the first
// insert locks the company.
//
// FT-005 and FT-006 have no input yet: no document is compared and no price
// comparison is stored.
func detectTx(ctx context.Context, tx pgx.Tx, newID func() (string, error), d detection) (raised, superseded int, err error) {
	q := intelligence.New(tx)
	rules, err := q.FindingRules(ctx, d.org)
	if errors.Is(err, pgx.ErrNoRows) {
		cfg := intel.DefaultFindingSettings()
		rules = intelligence.FindingRulesRow{DuplicateWindowMinutes: int32(cfg.DuplicateWindowMinutes), OutlierThresholdPercent: int32(cfg.OutlierThresholdPercent),
			TankTolerancePercent: int32(cfg.TankTolerancePercent), Enabled: []string{"FT-001", "FT-002", "FT-003", "FT-004"}}
	} else if err != nil {
		return 0, 0, err
	}
	var found []detected
	evaluated := []string{}
	for _, kind := range rules.Enabled {
		detect := map[intel.FindingType]func(context.Context, *intelligence.Queries, detection, intelligence.FindingRulesRow) ([]detected, bool, error){
			intel.FindingDuplicateFueling: repeatedFuelings, intel.FindingIncoherentReading: incoherentReadings,
			intel.FindingTankOverCapacity: tankMismatches, intel.FindingConsumptionOutlier: consumptionOutliers,
		}[intel.FindingType(kind)]
		if detect == nil {
			continue
		}
		items, complete, err := detect(ctx, q, d, rules)
		if err != nil {
			return 0, 0, err
		}
		found = append(found, items...)
		if complete {
			evaluated = append(evaluated, kind)
		}
	}
	if err := q.StartFindingRun(ctx, intelligence.StartFindingRunParams{OrgID: d.org, ID: d.run, OperationID: d.operation, MemberID: d.member,
		PeriodStart: pgtype.Date{Time: d.from, Valid: true}, PeriodEnd: pgtype.Date{Time: d.to, Valid: true}}); err != nil {
		return 0, 0, err
	}
	supported := make([]string, 0, len(found))
	for _, f := range found {
		supported = append(supported, string(f.signal.Type)+" "+f.subject)
		id, err := newID()
		if err != nil {
			return 0, 0, app.ErrUnavailable
		}
		f.evidence["source"], f.evidence["occurred_at"] = "detector", instant(f.at)
		evidence, err := json.Marshal(f.evidence)
		if err != nil {
			return 0, 0, app.ErrUnavailable
		}
		n, err := q.InsertDetectedFinding(ctx, intelligence.InsertDetectedFindingParams{OrgID: d.org, ID: id, FindingType: string(f.signal.Type), SubjectKey: f.subject,
			AssetID: f.asset, UnitID: f.unit, CostCentreID: f.centre, AuthorID: f.author, Severity: string(f.signal.Severity), MethodVersion: intel.FindingsMethodVersion,
			Title: f.signal.Title, NonProofNote: f.signal.NonProof, Evidence: evidence, RunID: d.run})
		if err != nil {
			return 0, 0, err
		}
		raised += int(n)
	}
	gone, err := q.SupersedeFindings(ctx, intelligence.SupersedeFindingsParams{RunID: d.run, OrgID: d.org, Supported: supported, Evaluated: evaluated,
		StartsAt: at(d.from), EndsAt: at(d.to), Untracked: d.untracked})
	if err != nil {
		return 0, 0, err
	}
	return raised, int(gone), q.FinishFindingRun(ctx, intelligence.FinishFindingRunParams{OrgID: d.org, ID: d.run, Raised: int32(raised), Superseded: int32(gone)})
}

func repeatedFuelings(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.RepeatedFuelings(ctx, intelligence.RepeatedFuelingsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), WindowMinutes: rules.DuplicateWindowMinutes, RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	var out []detected
	asked := map[string]bool{}
	for _, r := range rows {
		// The nearest earlier one is the question; three equal fuelings make two.
		if asked[r.SecondID] {
			continue
		}
		asked[r.SecondID] = true
		minutes := int(r.SecondAt.Time.Sub(r.FirstAt.Time) / time.Minute)
		out = append(out, detected{signal: intel.EvaluateFT001Duplicate(minutes, int(rules.DuplicateWindowMinutes), false), subject: "fueling:" + r.FirstID + ":" + r.SecondID,
			asset: r.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: r.SecondAt.Time,
			evidence: map[string]any{"fueling_ids": []string{r.FirstID, r.SecondID}, "first_at": instant(r.FirstAt.Time), "product": r.Product, "quantity_milli": r.Quantity,
				"paid_centavos": r.Paid, "minutes_between": minutes, "window_minutes": rules.DuplicateWindowMinutes}})
	}
	return out, len(rows) < maxDetected, nil
}

func incoherentReadings(ctx context.Context, q *intelligence.Queries, d detection, _ intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.SuspectReadings(ctx, intelligence.SuspectReadingsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	out := make([]detected, 0, len(rows))
	for _, r := range rows {
		evidence := map[string]any{"reading_id": r.ID, "value": r.Value, "meter_kind": r.Kind, "flags": r.Flags}
		if r.PreviousID != "" {
			evidence["previous_reading_id"], evidence["previous_value"], evidence["previous_at"] = r.PreviousID, r.PreviousValue, instant(r.PreviousAt.Time)
		}
		// The meter rules already decided that this reading breaks the sequence.
		out = append(out, detected{signal: intel.EvaluateFT002IncoherentMeter(true, 0, 0, 0, false), subject: "reading:" + r.ID, asset: r.AssetID, author: r.AuthorID,
			at: r.OccurredAt.Time, evidence: evidence})
	}
	return out, len(rows) < maxDetected, nil
}

func tankMismatches(ctx context.Context, q *intelligence.Queries, d detection, _ intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.TankMismatches(ctx, intelligence.TankMismatchesParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	out := make([]detected, 0, len(rows))
	for _, r := range rows {
		signal := intel.EvaluateFT003TankCapacity(r.Quantity, r.Capacity, 0, r.Incompatible)
		if !signal.Raised {
			// The registered tanks grew after the fueling was stored: the
			// question is answered.
			continue
		}
		out = append(out, detected{signal: signal, subject: "fueling:" + r.ID, asset: r.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: r.OccurredAt.Time,
			evidence: map[string]any{"fueling_ids": []string{r.ID}, "product": r.Product, "quantity_milli": r.Quantity, "capacity_milli": r.Capacity, "product_accepted": !r.Incompatible}})
	}
	return out, len(rows) < maxDetected, nil
}

func consumptionOutliers(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.FuelMeasurements(ctx, intelligence.FuelMeasurementsParams{OrgID: d.org})
	if err != nil {
		return nil, false, err
	}
	when := make(map[string]time.Time, len(rows))
	events := make([]intel.FuelMeasurement, 0, len(rows))
	for _, r := range rows {
		if r.EnteredTank {
			when[r.ID] = r.OccurredAt.Time
			events = append(events, intel.FuelMeasurement{ID: r.ID, AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID, HourMeter: r.HourMeter, Approved: r.State == "APPROVED",
				Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible, Full: r.Fill == "FULL", InPeriod: true, Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos})
		}
	}
	distance, _ := intel.ClosedIntervals(events)
	hours, _ := intel.ClosedHourIntervals(events)
	outliers := map[string]intel.ConsumptionOutlier{}
	ids := []string{}
	for _, v := range append(intel.ConsumptionOutliers(distance, int(rules.OutlierThresholdPercent)), intel.ConsumptionOutliers(hours, int(rules.OutlierThresholdPercent))...) {
		if closed := when[v.ClosedBy]; !closed.Before(d.from) && closed.Before(d.to) {
			outliers[v.ClosedBy] = v
			ids = append(ids, v.ClosedBy)
		}
	}
	complete := len(ids) < maxDetected
	if !complete {
		ids = ids[len(ids)-maxDetected:]
	}
	owners, err := q.FuelingOwners(ctx, intelligence.FuelingOwnersParams{OrgID: d.org, Ids: ids})
	if err != nil {
		return nil, false, err
	}
	out := make([]detected, 0, len(owners))
	for _, r := range owners {
		v := outliers[r.ID]
		unit := "METRE"
		if v.HourMeter {
			unit = "SECOND"
		}
		out = append(out, detected{signal: v.Signal, subject: "interval:" + r.ID, asset: v.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: when[r.ID],
			evidence: map[string]any{"fueling_ids": []string{r.ID}, "product": v.Product, "usage": v.Usage, "usage_unit": unit, "quantity_milli": v.Quantity,
				"baseline_usage": v.BaselineUsage, "baseline_quantity_milli": v.BaselineFuel, "baseline_spans": v.BaselineSpans, "threshold_percent": rules.OutlierThresholdPercent}})
	}
	return out, complete, nil
}
