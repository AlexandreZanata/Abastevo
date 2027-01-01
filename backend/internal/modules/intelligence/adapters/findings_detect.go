package adapters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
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
	// only limits the run to one type and one subject key: it answers whether
	// that difference exists and withdraws nothing.
	onlyType, onlySubject string
	// fuel reads the measured fuelings once for the types that need them.
	fuel func() (measuredFuel, error)
}

// measuredFuel is every fueling that entered a tank, in the order of the
// consumption rules, with the instant of each one.
type measuredFuel struct {
	when   map[string]time.Time
	events []intel.FuelMeasurement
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
// FT-005 needs the document comparison. FT-001 does not use a fiscal key.
func detectTx(ctx context.Context, tx pgx.Tx, newID func() (string, error), d detection) (raised, superseded int, err error) {
	q := intelligence.New(tx)
	rules, err := q.FindingRules(ctx, d.org)
	if errors.Is(err, pgx.ErrNoRows) {
		cfg := intel.DefaultFindingSettings()
		rules = intelligence.FindingRulesRow{DuplicateWindowMinutes: int32(cfg.DuplicateWindowMinutes), MaxSpeedKmh: int32(cfg.MaxSpeedKmh), OutlierThresholdPercent: int32(cfg.OutlierThresholdPercent),
			TankTolerancePercent: int32(cfg.TankTolerancePercent), MinSampleIntervals: intel.DefaultMinSample, PriceThresholdPercent: int32(cfg.PriceThresholdPercent), PriceMinDiffCents: cfg.PriceMinDiffCents, ReferenceSource: "OFFICIAL", Enabled: []string{"FT-001", "FT-002", "FT-003", "FT-004", "FT-005", "FT-006"}}
	} else if err != nil {
		return 0, 0, err
	}
	d.fuel = sync.OnceValues(func() (measuredFuel, error) { return measurements(ctx, q, d.org) })
	var found []detected
	evaluated, used := []string{}, []string{}
	for _, kind := range rules.Enabled {
		if d.onlyType != "" && kind != d.onlyType {
			continue
		}
		if kind == string(intel.FindingPriceAboveReference) {
			ready, err := q.HasPriceInputs(ctx, d.org)
			if err != nil {
				return 0, 0, err
			}
			if !ready {
				continue
			}
		}
		detect := map[intel.FindingType]func(context.Context, *intelligence.Queries, detection, intelligence.FindingRulesRow) ([]detected, bool, error){
			intel.FindingDuplicateFueling: repeatedFuelings, intel.FindingIncoherentReading: incoherentReadings,
			intel.FindingTankOverCapacity: tankMismatches, intel.FindingConsumptionOutlier: consumptionOutliers,
			intel.FindingDocumentDivergent: documentDivergences, intel.FindingPriceAboveReference: priceMismatches,
		}[intel.FindingType(kind)]
		if detect == nil {
			continue
		}
		used = append(used, kind)
		items, complete, err := detect(ctx, q, d, rules)
		if err != nil {
			return 0, 0, err
		}
		if d.onlySubject != "" {
			items = slices.DeleteFunc(items, func(f detected) bool { return f.subject != d.onlySubject })
		}
		found = append(found, items...)
		if complete {
			evaluated = append(evaluated, kind)
		}
	}
	// BR-FIND-011: what this run applied, whatever the company changes later.
	parameters, err := json.Marshal(map[string]any{"types": used, "duplicate_window_minutes": rules.DuplicateWindowMinutes, "max_speed_kmh": rules.MaxSpeedKmh,
		"outlier_threshold_percent": rules.OutlierThresholdPercent,
		"min_sample_intervals":      rules.MinSampleIntervals, "meter_distance_per_hour": meter.DefaultDistancePerHour,
		"reference_source": rules.ReferenceSource, "price_threshold_percent": rules.PriceThresholdPercent, "price_min_diff_cents": rules.PriceMinDiffCents})
	if err != nil {
		return 0, 0, app.ErrUnavailable
	}
	if err := q.StartFindingRun(ctx, intelligence.StartFindingRunParams{OrgID: d.org, ID: d.run, OperationID: d.operation, MemberID: d.member, MethodVersion: intel.FindingsMethodVersion, Parameters: parameters,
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
	if _, err = q.ClearUnsupportedNotes(ctx, intelligence.ClearUnsupportedNotesParams{OrgID: d.org, Supported: supported}); err != nil {
		return 0, 0, err
	}
	var gone int64
	if d.onlySubject == "" {
		if gone, err = q.SupersedeFindings(ctx, intelligence.SupersedeFindingsParams{RunID: d.run, OrgID: d.org, Supported: supported, Evaluated: evaluated,
			StartsAt: at(d.from), EndsAt: at(d.to), Untracked: d.untracked}); err != nil {
			return 0, 0, err
		}
		if _, err = q.NoteUnsupportedFindings(ctx, intelligence.NoteUnsupportedFindingsParams{RunID: d.run, OrgID: d.org, Supported: supported, Evaluated: evaluated,
			StartsAt: at(d.from), EndsAt: at(d.to)}); err != nil {
			return 0, 0, err
		}
	}
	return raised, int(gone), q.FinishFindingRun(ctx, intelligence.FinishFindingRunParams{OrgID: d.org, ID: d.run, Raised: int32(raised), Superseded: int32(gone)})
}

func repeatedFuelings(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.RepeatedFuelings(ctx, intelligence.RepeatedFuelingsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), WindowMinutes: rules.DuplicateWindowMinutes, RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	receipts, err := q.SharedReceipts(ctx, intelligence.SharedReceiptsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), WindowMinutes: rules.DuplicateWindowMinutes, RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	complete := len(rows) < maxDetected && len(receipts) < maxDetected
	var named intelligence.SharedDocumentsParams
	for _, r := range rows {
		named.FirstIds, named.SecondIds = append(named.FirstIds, r.FirstID), append(named.SecondIds, r.SecondID)
	}
	for _, r := range receipts {
		named.FirstIds, named.SecondIds = append(named.FirstIds, r.FirstID), append(named.SecondIds, r.SecondID)
	}
	if len(named.FirstIds) == 0 {
		return nil, complete, nil
	}
	named.OrgID = d.org
	documents, err := q.SharedDocuments(ctx, named)
	if err != nil {
		return nil, false, err
	}
	shared := map[string][]string{}
	for _, r := range documents {
		shared[r.FirstID+":"+r.SecondID] = r.DocumentIds
	}
	var out []detected
	asked := map[string]bool{}
	pair := func(r intelligence.RepeatedFuelingsRow) map[string]any {
		key := r.FirstID + ":" + r.SecondID
		asked[key] = true
		minutes := int(r.SecondAt.Time.Sub(r.FirstAt.Time) / time.Minute)
		evidence := map[string]any{"fueling_ids": []string{r.FirstID, r.SecondID}, "first_at": instant(r.FirstAt.Time), "product": r.Product, "quantity_milli": r.Quantity,
			"paid_centavos": r.Paid, "minutes_between": minutes, "window_minutes": rules.DuplicateWindowMinutes}
		if len(shared[key]) > 0 {
			evidence["document_ids"] = shared[key]
		}
		out = append(out, detected{signal: intel.EvaluateFT001Duplicate(minutes, int(rules.DuplicateWindowMinutes), len(shared[key]) > 0), subject: "fueling:" + key,
			asset: r.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: r.SecondAt.Time, evidence: evidence})
		return evidence
	}
	for _, r := range rows {
		pair(r)
	}
	// One receipt on two fuelings is a question too, whatever their values.
	for _, r := range receipts {
		if asked[r.FirstID+":"+r.SecondID] {
			continue
		}
		evidence := pair(intelligence.RepeatedFuelingsRow{FirstID: r.FirstID, SecondID: r.SecondID, AssetID: r.AssetID, AuthorID: r.AuthorID, UnitID: r.UnitID, CostCentreID: r.CostCentreID,
			FirstAt: r.FirstAt, SecondAt: r.SecondAt, Product: r.Product, Quantity: r.Quantity, Paid: r.Paid})
		evidence["first_quantity_milli"], evidence["first_paid_centavos"] = r.FirstQuantity, r.FirstPaid
	}
	if len(out) >= maxDetected {
		out, complete = out[:maxDetected], false
	}
	return out, complete, nil
}

func incoherentReadings(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.SuspectReadings(ctx, intelligence.SuspectReadingsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	speedRows, err := q.OdometerSpeedCandidates(ctx, intelligence.OdometerSpeedCandidatesParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	maxSpeed := int(rules.MaxSpeedKmh)
	if maxSpeed <= 0 {
		maxSpeed = intel.DefaultFindingSettings().MaxSpeedKmh
	}
	broken := map[string]bool{}
	hasFuel := slices.ContainsFunc(rows, func(r intelligence.SuspectReadingsRow) bool { return len(r.FuelingIds) > 0 }) ||
		slices.ContainsFunc(speedRows, func(r intelligence.OdometerSpeedCandidatesRow) bool { return len(r.FuelingIds) > 0 })
	if hasFuel {
		fuel, err := d.fuel()
		if err != nil {
			return nil, false, err
		}
		broken = intel.SuspectReadingsInSpans(fuel.events)
	}
	out := make([]detected, 0, len(rows)+len(speedRows))
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.ID] = true
		flags := r.Flags
		if flags == nil {
			flags = []string{}
		}
		evidence := map[string]any{"reading_id": r.ID, "value": r.Value, "meter_kind": r.Kind, "flags": flags, "origin": r.Origin, "fueling_ids": r.FuelingIds, "trip_ids": r.TripIds}
		if r.PreviousID != "" {
			evidence["previous_reading_id"], evidence["previous_value"], evidence["previous_at"] = r.PreviousID, r.PreviousValue, instant(r.PreviousAt.Time)
		}
		if r.NextID != "" {
			evidence["next_reading_id"], evidence["next_value"], evidence["next_at"] = r.NextID, r.NextValue, instant(r.NextAt.Time)
		}
		// The limit of the meter rules, which decided that this reading breaks
		// the sequence. An hour meter never runs more than the clock.
		evidence["limit_per_hour"] = int64(maxSpeed) * 1000
		evidence["max_speed_kmh"] = maxSpeed
		if r.Kind == string(meter.HourMeter) {
			evidence["limit_per_hour"] = int64(3600)
		}
		invalidated := []string{}
		if slices.ContainsFunc(r.FuelingIds, func(id string) bool { return broken[id] }) {
			invalidated = append(invalidated, "CONSUMPTION_INTERVAL")
		}
		if r.ApprovedTrip {
			invalidated = append(invalidated, "TRIP_DISTANCE")
		}
		evidence["invalidates"] = invalidated
		out = append(out, detected{signal: intel.EvaluateFT002IncoherentMeter(true, 0, 0, 0, false).InvalidatingFigure(len(invalidated) > 0), subject: "reading:" + r.ID, asset: r.AssetID, author: r.AuthorID,
			at: r.OccurredAt.Time, evidence: evidence})
	}
	for _, r := range speedRows {
		if seen[r.ID] {
			continue
		}
		deltaM := r.Value - r.PreviousValue
		deltaS := int64(r.OccurredAt.Time.Sub(r.PreviousAt.Time) / time.Second)
		signal := intel.EvaluateFT002IncoherentMeter(false, deltaM, deltaS, maxSpeed, false)
		if !signal.Raised {
			continue
		}
		flags := r.Flags
		if flags == nil {
			flags = []string{}
		}
		evidence := map[string]any{"reading_id": r.ID, "value": r.Value, "meter_kind": string(meter.Odometer), "flags": flags, "origin": r.Origin,
			"fueling_ids": r.FuelingIds, "trip_ids": r.TripIds, "previous_reading_id": r.PreviousID, "previous_value": r.PreviousValue,
			"previous_at": instant(r.PreviousAt.Time), "max_speed_kmh": maxSpeed, "limit_per_hour": int64(maxSpeed) * 1000}
		invalidated := []string{}
		if slices.ContainsFunc(r.FuelingIds, func(id string) bool { return broken[id] }) {
			invalidated = append(invalidated, "CONSUMPTION_INTERVAL")
		}
		if r.ApprovedTrip {
			invalidated = append(invalidated, "TRIP_DISTANCE")
		}
		evidence["invalidates"] = invalidated
		out = append(out, detected{signal: signal.InvalidatingFigure(len(invalidated) > 0), subject: "reading:" + r.ID, asset: r.AssetID, author: r.AuthorID,
			at: r.OccurredAt.Time, evidence: evidence})
	}
	complete := len(rows) < maxDetected && len(speedRows) < maxDetected
	return out, complete, nil
}

func documentDivergences(ctx context.Context, q *intelligence.Queries, d detection, _ intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.DocumentFuelingComparisons(ctx, intelligence.DocumentFuelingComparisonsParams{OrgID: d.org, StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected})
	if err != nil {
		return nil, false, err
	}
	out := make([]detected, 0, len(rows))
	for _, r := range rows {
		signal := intel.EvaluateFT005DocDivergence(r.RecordedCentavos, r.DocumentCentavos, r.IssuerMismatch)
		if !signal.Raised {
			continue
		}
		evidence := map[string]any{"document_id": r.DocumentID, "target_kind": r.TargetKind, "target_id": r.TargetID,
			"recorded_centavos": r.RecordedCentavos, "document_centavos": r.DocumentCentavos, "issuer_mismatch": r.IssuerMismatch, "has_total": r.HasTotal}
		if r.TargetKind == "FUELING" {
			evidence["fueling_ids"] = []string{r.TargetID}
		}
		out = append(out, detected{signal: signal, subject: "document:" + r.DocumentID + ":" + r.TargetID, asset: r.AssetID, unit: r.UnitID, centre: r.CostCentreID,
			author: r.AuthorID, at: r.OccurredAt.Time, evidence: evidence})
	}
	return out, len(rows) < maxDetected, nil
}

func priceMismatches(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	rows, err := q.PriceFindingCandidates(ctx, intelligence.PriceFindingCandidatesParams{OrgID: d.org,
		StartsAt: at(d.from), EndsAt: at(d.to), RowLimit: maxDetected, Source: rules.ReferenceSource,
		MinimumDifference: rules.PriceMinDiffCents, Threshold: rules.PriceThresholdPercent})
	if err != nil {
		return nil, false, err
	}
	out := make([]detected, 0, len(rows))
	for _, r := range rows {
		signal := intel.EvaluateFT006PriceAboveRef(r.EffectiveUnitPriceMilli, r.ReferencePrice, r.Difference, int(rules.PriceThresholdPercent), rules.PriceMinDiffCents)
		if !signal.Raised {
			continue
		}
		out = append(out, detected{signal: signal, subject: "fueling:" + r.ID, asset: r.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: r.OccurredAt.Time,
			evidence: map[string]any{"fueling_ids": []string{r.ID}, "fueling_revision": r.FuelingRevision, "comparison_id": r.ComparisonID,
				"product": r.Product, "unit": r.Unit, "reference_source": r.ReferenceSource, "effective_unit_milli": r.EffectiveUnitPriceMilli,
				"reference_unit_milli": r.ReferencePrice, "difference_centavos": r.Difference, "price_threshold_percent": rules.PriceThresholdPercent, "price_min_diff_cents": rules.PriceMinDiffCents}})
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
			evidence: map[string]any{"fueling_ids": []string{r.ID}, "product": r.Product, "quantity_milli": r.Quantity, "capacity_milli": r.Capacity, "product_accepted": !r.Incompatible, "limit_milli": r.TankLimit}})
	}
	return out, len(rows) < maxDetected, nil
}

func consumptionOutliers(ctx context.Context, q *intelligence.Queries, d detection, rules intelligence.FindingRulesRow) ([]detected, bool, error) {
	fuel, err := d.fuel()
	if err != nil {
		return nil, false, err
	}
	when, events := fuel.when, fuel.events
	distance, _ := intel.ClosedIntervals(events)
	hours, _ := intel.ClosedHourIntervals(events)
	threshold, minimum := int(rules.OutlierThresholdPercent), int(rules.MinSampleIntervals)
	spans := map[string]intel.ConsumptionSpan{}
	for _, byHours := range []bool{false, true} {
		closed, _ := intel.ConsumptionSpans(events, byHours)
		for _, v := range closed {
			spans[v.ClosedBy] = v
		}
	}
	outliers := map[string]intel.ConsumptionOutlier{}
	ids := []string{}
	for _, v := range append(intel.ConsumptionOutliers(distance, threshold, minimum), intel.ConsumptionOutliers(hours, threshold, minimum)...) {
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
	between := intel.SpanFuelings(events)
	for _, r := range owners {
		v := outliers[r.ID]
		unit := "METRE"
		if v.HourMeter {
			unit = "SECOND"
		}
		interval := []string{spans[r.ID].OpenedBy}
		for _, m := range between(spans[r.ID]) {
			interval = append(interval, m.ID)
		}
		out = append(out, detected{signal: v.Signal, subject: "interval:" + r.ID, asset: v.AssetID, unit: r.UnitID, centre: r.CostCentreID, author: r.AuthorID, at: when[r.ID],
			evidence: map[string]any{"fueling_ids": []string{r.ID}, "product": v.Product, "usage": v.Usage, "usage_unit": unit, "quantity_milli": v.Quantity,
				"baseline_usage": v.BaselineUsage, "baseline_quantity_milli": v.BaselineFuel, "baseline_spans": v.BaselineSpans, "threshold_percent": rules.OutlierThresholdPercent,
				"interval_fueling_ids": interval, "baseline_fueling_ids": v.Baseline}})
	}
	return out, complete, nil
}

func measurements(ctx context.Context, q *intelligence.Queries, org string) (measuredFuel, error) {
	rows, err := q.FuelMeasurements(ctx, intelligence.FuelMeasurementsParams{OrgID: org})
	if err != nil {
		return measuredFuel{}, err
	}
	when := make(map[string]time.Time, len(rows))
	events := make([]intel.FuelMeasurement, 0, len(rows))
	for _, r := range rows {
		if r.EnteredTank {
			when[r.ID] = r.OccurredAt.Time
			events = append(events, intel.FuelMeasurement{ID: r.ID, AssetID: r.AssetID, Product: r.Product, Unit: r.Unit, Segment: r.SegmentID, HourMeter: r.HourMeter, Approved: r.State == "APPROVED",
				Valid: r.ValidReading, SingleTank: r.SingleTank, Compatible: r.Compatible, Full: r.Fill == "FULL", InPeriod: true, Reading: r.Reading, Quantity: r.Quantity, Cents: r.PaidCentavos, Tank: int(r.TankNumber)})
		}
	}
	if err := tankGroups(ctx, q, org, events); err != nil {
		return measuredFuel{}, err
	}
	return measuredFuel{when: when, events: events}, nil
}

// raiseNamed evaluates one type over the records that its subject key names and
// raises the finding when the rule finds the difference. Without it, or for a
// type that the company switched off, there is nothing to raise.
func (s *Store) raiseNamed(ctx context.Context, tx pgx.Tx, org, member string, in app.DecideFindingInput) (map[string]any, error) {
	q := intelligence.New(tx)
	kind := cmp.Or(in.SyntheticSignalKind, string(intel.FindingDuplicateFueling))
	parts := strings.Split(in.SubjectKey, ":")
	record := parts[len(parts)-1]
	if len(parts) < 2 || !validUUID(record) {
		return nil, app.ErrInvalid
	}
	when, err := q.FindingRecordInstant(ctx, intelligence.FindingRecordInstantParams{OrgID: org, RecordID: record, Reading: parts[0] == "reading"})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, app.ErrInvalid
	} else if err != nil {
		return nil, err
	}
	run, err := s.NewID()
	if err != nil {
		return nil, app.ErrUnavailable
	}
	raised, _, err := detectTx(ctx, tx, s.NewID, detection{org: org, run: run, operation: in.OperationID, member: member, from: when.Time, to: when.Time.Add(time.Microsecond),
		onlyType: kind, onlySubject: in.SubjectKey})
	if err != nil {
		return nil, mapPGErr(err)
	}
	finding, err := q.FindingBySubject(ctx, intelligence.FindingBySubjectParams{OrgID: org, FindingType: kind, SubjectKey: in.SubjectKey, MethodVersion: intel.FindingsMethodVersion})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, app.ErrInvalid
	} else if err != nil {
		return nil, err
	}
	if raised == 0 {
		return map[string]any{"finding_id": finding.ID, "deduplicated": true}, nil
	}
	return map[string]any{"finding_id": finding.ID, "deduplicated": false, "state": finding.State, "severity": finding.Severity}, nil
}
