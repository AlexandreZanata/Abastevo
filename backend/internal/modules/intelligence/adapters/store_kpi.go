package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/plan"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// fleetAvailability adds up what each asset was in service and stopped in the
// last 30 days. Without one recorded stop there is no history to show, and the
// answer is never 100 % by default (BR-KPI-003, IND-012).
func fleetAvailability(ctx context.Context, queries *intelligence.Queries, org string) (intel.AvailabilitySummary, error) {
	rows, err := queries.AvailabilityPeriods(ctx, org)
	if err != nil {
		return intel.AvailabilitySummary{}, err
	}
	var active, stopped int64
	for len(rows) > 0 {
		var service, stops []plan.HoldWindow
		first, n := rows[0], 0
		for ; n < len(rows) && rows[n].AssetID == first.AssetID; n++ {
			w := plan.HoldWindow{Start: rows[n].StartsAt.Time, End: rows[n].EndsAt.Time}
			if rows[n].Service {
				service = append(service, w)
			} else {
				stops = append(stops, w)
			}
		}
		in, out := plan.InServiceSeconds(service, stops, first.Since.Time, first.Until.Time)
		active, stopped, rows = active+in, stopped+out, rows[n:]
	}
	if stopped == 0 {
		active = 0
	}
	return intel.ComputeAvailability(active, stopped), nil
}

func (s *Store) KPIOverview(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, q app.KPIOverviewQuery) (app.KPIOverviewView, error) {
	org := scope.OrgID().String()
	if q.Dimension == "" {
		q.Dimension = "ORG"
	}
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.KpiPolicy(), false, func(tx pgx.Tx) (app.KPIOverviewView, error) {
		queries := intelligence.New(tx)
		w, err := resolveWindow(ctx, queries, org, q)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		usage, err := readObservedUsage(ctx, queries, org, w)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		totals, err := costTotals(ctx, tx, org, nil, w, q.IncludePending, usage)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		fuel, err := fuelIndicators(ctx, queries, org, w)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		values := []app.KPIValueView{
			totals["FUEL"].value("IND-001", "Gasto com combustível", q.IncludePending),
			totals["ALL"].value("IND-008", "Custo operacional total", q.IncludePending),
			totals["MAINTENANCE"].value("IND-011", "Custo de manutenção", q.IncludePending),
		}
		values = append(values, fuel...)
		values = append(values, usage.indicators(totals["ALL"])...)
		if w != (costWindow{}) {
			return completeOverview(q, values, []app.PriceComparisonView{}, true), nil
		}
		pendingTrips, err := queries.PendingTripCount(ctx, org)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		var openFindings, pendingReview, unrecDocs int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM org_findings WHERE org_id=$1::uuid AND state IN('OPEN','IN_REVIEW')`, org).Scan(&openFindings); err != nil {
			return app.KPIOverviewView{}, err
		}
		allowed, err := s.Authority.ActivationPermissionsTx(ctx, tx, scope, actor, member)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		activation, err := readActivation(ctx, queries, org, allowed)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM org_work_orders WHERE org_id=$1::uuid AND state IN('REQUESTED','QUOTED')`, org).Scan(&pendingReview); err != nil {
			return app.KPIOverviewView{}, err
		}
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM org_documents WHERE org_id=$1::uuid AND storage_state='STORED'`, org).Scan(&unrecDocs); err != nil {
			return app.KPIOverviewView{}, err
		}

		pendingReview += totals["ALL"].directPending + int(pendingTrips)
		avail, err := fleetAvailability(ctx, queries, org)
		if err != nil {
			return app.KPIOverviewView{}, err
		}

		// Stored price comparisons
		cmpRows, err := tx.Query(ctx, `
			SELECT id::text,fueling_id::text,reference_source,methodology_version,status,insufficiency_reason,place_rule,product,price_condition,coverage_stations,difference_cents,difference_per_unit_milli
			FROM org_price_comparisons WHERE org_id=$1::uuid ORDER BY computed_at DESC LIMIT 50`, org)
		if err != nil {
			return app.KPIOverviewView{}, err
		}
		var cmps []app.PriceComparisonView
		var priceDiffSum int64
		var comparedN, totalCmp int
		for cmpRows.Next() {
			var cv app.PriceComparisonView
			if err := cmpRows.Scan(&cv.ID, &cv.FuelingID, &cv.ReferenceSource, &cv.MethodologyVersion, &cv.Status, &cv.InsufficiencyReason, &cv.PlaceRule, &cv.Product, &cv.PriceCondition, &cv.CoverageStations, &cv.DifferenceCents, &cv.DifferencePerUnitMilli); err != nil {
				cmpRows.Close()
				return app.KPIOverviewView{}, err
			}
			totalCmp++
			if cv.Status == "COMPUTED" && cv.DifferenceCents != nil {
				comparedN++
				priceDiffSum += *cv.DifferenceCents
				cv.DisplayNote = "Diferença em relação à referência para revisão operacional"
			}
			cmps = append(cmps, cv)
		}
		if err := cmpRows.Err(); err != nil {
			cmpRows.Close()
			return app.KPIOverviewView{}, err
		}
		cmpRows.Close()

		values = append(values, []app.KPIValueView{
			{IndicatorID: "IND-012", NamePT: "Disponibilidade da frota", Status: avail.Status, InsufficiencyReason: string(avail.Reason), ValueRational: avail.Ratio, DisplayValue: avail.Percent1DP, Unit: "%", Numerator: avail.AvailableSeconds, Denominator: avail.ActiveSeconds, MethodVersion: intel.KPIVersion},
			{IndicatorID: "IND-013", NamePT: "Registros aguardando revisão", Status: "COMPUTED", DisplayValue: strconv.Itoa(pendingReview), Unit: "count", Numerator: int64(pendingReview), MethodVersion: intel.KPIVersion},
			{IndicatorID: "IND-014", NamePT: "Documentos não conciliados", Status: "COMPUTED", DisplayValue: strconv.Itoa(unrecDocs), Unit: "count", Numerator: int64(unrecDocs), MethodVersion: intel.KPIVersion},
			syncReviewValue(activation),
			{IndicatorID: "IND-019", NamePT: "Achados em aberto", Status: "COMPUTED", DisplayValue: strconv.Itoa(openFindings), Unit: "count", Numerator: int64(openFindings), MethodVersion: intel.KPIVersion},
		}...)
		if comparedN > 0 {
			values = append(values, app.KPIValueView{IndicatorID: "IND-016", NamePT: fmt.Sprintf("Diferença em relação à referência (%d de %d comparados)", comparedN, totalCmp), Status: "COMPUTED", DisplayValue: strconv.FormatInt(priceDiffSum, 10), Unit: "centavos", Numerator: priceDiffSum, ApprovedCount: comparedN, MethodVersion: intel.PriceMethodologyVersion})
		} else {
			values = append(values, app.KPIValueView{IndicatorID: "IND-016", NamePT: "Diferença em relação à referência", Status: "INSUFFICIENT_DATA", InsufficiencyReason: string(intel.ReasonNoReference), Unit: "centavos", MethodVersion: intel.PriceMethodologyVersion})
		}

		out := completeOverview(q, values, cmps, false)
		out.Activation = activation
		return out, nil
	})
}

func consumptionValues(cons intel.ConsumptionSummary, excluded int, hours bool) []app.KPIValueView {
	values := []app.KPIValueView{
		{IndicatorID: "IND-003", NamePT: "Consumo (km/L)", Unit: "km/L"},
		{IndicatorID: "IND-004", NamePT: "Consumo (L/100 km)", Unit: "L/100km"},
		{IndicatorID: "IND-006", NamePT: "Custo de combustível por km", Unit: "centavos/km"},
	}
	if hours {
		values = []app.KPIValueView{
			{IndicatorID: "IND-005", NamePT: "Consumo por hora (L/h)", Unit: "L/h"},
			{IndicatorID: "IND-007", NamePT: "Custo de combustível por hora", Unit: "centavos/h"},
		}
	}
	for i := range values {
		v := &values[i]
		v.Status, v.InsufficiencyReason = cons.Status, string(cons.Reason)
		v.ApprovedCount, v.ExcludedCount = cons.SampleCount, excluded
		v.SampleSmall, v.MethodVersion = cons.SmallSample, intel.KPIVersion
	}
	if cons.Status == "COMPUTED" && hours {
		values[0].ValueRational, values[0].DisplayValue = cons.LitresPerHourRat, cons.LitresPerHour2DP
		values[0].Numerator, values[0].Denominator = cons.QuantityMilli, cons.HourSeconds
		values[1].DisplayValue = strconv.FormatInt(cons.CentsPerHourRounded, 10)
		values[1].Numerator, values[1].Denominator = cons.CostCentavos, cons.HourSeconds
	} else if cons.Status == "COMPUTED" {
		values[0].ValueRational, values[0].DisplayValue = cons.KmPerUnitRat, cons.KmPerUnit2DP
		values[0].Numerator, values[0].Denominator = cons.DistanceM, cons.QuantityMilli
		values[1].DisplayValue = cons.LitresPer100Km2DP
		values[1].Numerator, values[1].Denominator = cons.QuantityMilli, cons.DistanceM
		values[2].DisplayValue = strconv.FormatInt(cons.CentsPerKmRounded, 10)
		values[2].Numerator, values[2].Denominator = cons.CostCentavos, cons.DistanceM
	}
	return values
}

func completeOverview(q app.KPIOverviewQuery, values []app.KPIValueView, cmps []app.PriceComparisonView, filtered bool) app.KPIOverviewView {
	// Ensure all registered IND-001..IND-020 appear in values deterministically.
	present := make(map[string]app.KPIValueView, len(values))
	for _, v := range values {
		present[v.IndicatorID] = v
	}
	specs := intel.Indicators()
	complete := make([]app.KPIValueView, 0, len(specs))
	for _, spec := range specs {
		if existing, ok := present[spec.ID]; ok {
			complete = append(complete, existing)
			continue
		}
		reason := intel.ReasonNoClosedInterval
		switch spec.ID {
		case "IND-005", "IND-007", "IND-018":
			reason = intel.ReasonNoHourBasis
		case "IND-009":
			reason = intel.ReasonNoDistanceBasis
		case "IND-010":
			reason = intel.ReasonZeroDenominator
		case "IND-020":
			reason = intel.ReasonZeroBaseline
		}
		if filtered {
			// These records have no matching historical attribution.
			// Returning an organization total here would falsify the scope.
			reason = intel.ReasonMethodUnsupported
		}
		complete = append(complete, app.KPIValueView{
			IndicatorID:         spec.ID,
			NamePT:              spec.NamePT,
			Status:              "INSUFFICIENT_DATA",
			InsufficiencyReason: string(reason),
			Unit:                spec.Unit,
			MethodVersion:       intel.KPIVersion,
		})
	}

	return app.KPIOverviewView{
		Dimension: q.Dimension, DimensionID: q.DimensionID,
		IncludePending:   q.IncludePending,
		Registry:         specs,
		Values:           complete,
		PriceComparisons: cmps,
	}
}

// ListFindings starts with what waits for a decision, the most severe first
// (BR-FIND-009).
func (s *Store) ListFindings(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, forReview bool) ([]app.FindingView, error) {
	org := scope.OrgID().String()
	policy := app.FindingReadPolicy()
	if forReview {
		policy = app.FindingResolvePolicy(false)
	}
	return withOrgReadTx(ctx, s, scope, actor, member, org, policy, false, func(tx pgx.Tx) ([]app.FindingView, error) {
		rows, err := tx.Query(ctx, `
			SELECT id::text,finding_type,subject_key,COALESCE(asset_id::text,''),COALESCE(author_membership_id::text,''),
			       severity,state,method_version,title,non_proof_note,evidence_json,
			       COALESCE(assigned_membership_id::text,''),COALESCE(decided_by_membership_id::text,''),
			       decision_reason,followup_action,COALESCE(run_id::text,''),COALESCE(superseded_by_run_id::text,''),revision,created_at
			FROM org_findings WHERE org_id=$1::uuid
			ORDER BY state IN('OPEN','IN_REVIEW') DESC, CASE WHEN state IN('OPEN','IN_REVIEW') THEN array_position(ARRAY['HIGH','MEDIUM','LOW'],severity) END, created_at DESC, id LIMIT 200`, org)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []app.FindingView{}
		for rows.Next() {
			var f app.FindingView
			var cr time.Time
			if err := rows.Scan(&f.ID, &f.FindingType, &f.SubjectKey, &f.AssetID, &f.AuthorID, &f.Severity, &f.State, &f.MethodVersion,
				&f.Title, &f.NonProofNote, &f.Evidence, &f.AssignedID, &f.DecidedByID, &f.DecisionReason, &f.FollowupAction,
				&f.RunID, &f.SupersededByRun, &f.Revision, &cr); err != nil {
				return nil, err
			}
			f.CreatedAt = cr.UTC().Format(time.RFC3339Nano)
			out = append(out, f)
		}
		return out, rows.Err()
	})
}

func (s *Store) DecideFinding(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.DecideFindingInput) (map[string]any, bool, error) {
	if !s.ready(true) {
		return nil, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	reqHash, err := app.HashRequest(in)
	if err != nil {
		return nil, false, err
	}
	var out map[string]any
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.FindingResolvePolicy(true), false); err != nil {
			return err
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "find.decide", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		switch in.Action {
		case "BENCHMARK":
			// EMP-REL-010 (VAL-37): Repeatable synthetic fleet capacity benchmark inside scoped transaction.
			count := in.BenchmarkSyntheticCount
			if count <= 0 || count > 5000 {
				count = 500
			}
			start := time.Now()
			sum := int64(0)
			for i := 0; i < count; i++ {
				iv := intel.ComputeDistanceConsumption([]intel.RatioInterval{{Product: "DIESEL_S10", DistanceM: 612000 + int64(i), QuantityMilli: 180000, CostCentavos: 116820}})
				if iv.Status == "COMPUTED" {
					sum += iv.DistanceM
				}
			}
			elapsedMS := time.Since(start).Milliseconds()
			out = map[string]any{"synthetic_intervals": count, "total_distance_m": sum, "elapsed_ms": elapsedMS, "mode": "SYNTHETIC_HOST_BENCHMARK"}
		case "RAISE_OR_DETECT":
			fType := in.SyntheticSignalKind
			if fType == "" {
				fType = "FT-001"
			}
			sev := in.Severity
			if sev == "" {
				sev = "MEDIUM"
			}
			subj := in.SubjectKey
			if subj == "" {
				subj = in.OperationID
			}
			fid, _ := s.NewID()
			var existingID string
			err := tx.QueryRow(ctx, `SELECT id::text FROM org_findings WHERE org_id=$1::uuid AND finding_type=$2 AND subject_key=$3 AND method_version='findings-v1' AND state IN('OPEN','IN_REVIEW')`,
				org, fType, subj).Scan(&existingID)
			if err == nil {
				out = map[string]any{"finding_id": existingID, "deduplicated": true}
			} else {
				sig := intel.FindingSignal{Type: intel.FindingType(fType), Severity: intel.FindingSeverity(sev), Title: "Diferença operacional para revisão", NonProof: "Sinal para revisão; não altera registros nem comprova irregularidade."}
				if fType == "FT-006" {
					sig.Title = "Preço registrado acima da referência comparável"
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,author_membership_id,severity,state,method_version,title,non_proof_note,evidence_json)
					VALUES($1::uuid,$2::uuid,$3,$4,$5::uuid,$6::uuid,$7,'OPEN','findings-v1',$8,$9,'{"source":"detector"}'::jsonb)`,
					org, fid, fType, subj, optText(in.AssetID), optText(in.AuthorID), sev, sig.Title, sig.NonProof); err != nil {
					return mapPGErr(err)
				}
				out = map[string]any{"finding_id": fid, "deduplicated": false, "state": "OPEN", "severity": sev}
			}
		case "REPROCESS":
			runID, err := s.NewID()
			if err != nil {
				return app.ErrUnavailable
			}
			now := time.Now().UTC()
			window := detection{org: org, run: runID, operation: in.OperationID, member: member, from: now.AddDate(0, -1, 0), to: now, untracked: true}
			if in.PeriodStart != "" {
				if window.from, err = parseDay(in.PeriodStart); err != nil {
					return app.ErrInvalid
				}
			}
			if in.PeriodEnd != "" {
				if window.to, err = parseDay(in.PeriodEnd); err != nil {
					return app.ErrInvalid
				}
				window.to = window.to.AddDate(0, 0, 1) // The last day counts whole.
			}
			if !window.from.Before(window.to) || window.to.Sub(window.from) > maxDetectionWindow {
				return app.ErrInvalid
			}
			raised, superseded, err := detectTx(ctx, tx, s.NewID, window)
			if err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"run_id": runID, "state": "COMPLETED", "raised_count": raised, "superseded_count": superseded}
		default:
			if !validUUID(in.FindingID) {
				return app.ErrInvalid
			}
			var curState string
			var authorID pgtype.Text
			var rev int64
			err := tx.QueryRow(ctx, `SELECT state, COALESCE(author_membership_id::text,''), revision FROM org_findings WHERE org_id=$1::uuid AND id=$2::uuid FOR UPDATE`,
				org, in.FindingID).Scan(&curState, &authorID, &rev)
			if err != nil {
				return mapPGErr(err)
			}
			if in.Revision != nil && rev != *in.Revision {
				return app.ErrConflict
			}
			if in.Action != "RELEASE" {
				// B-BR-EMP-725: nor a finding of the person behind a delegation.
				queries := intelligence.New(tx)
				employees, err := queries.FindingEmployees(ctx, intelligence.FindingEmployeesParams{OrgID: org, FindingID: in.FindingID})
				if err != nil {
					return err
				}
				free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, in.FindingID, employees...)
				if err != nil {
					return err
				}
				// BR-FIND-007: nor one's own record, by whatever membership.
				own, err := queries.MemberIsOneOf(ctx, intelligence.MemberIsOneOfParams{OrgID: org, MemberID: member, AuthorID: authorID.String, Employees: employees})
				if err != nil {
					return err
				}
				if own || !free {
					return app.ErrFindingSelfResolve
				}
			}
			switch in.Action {
			case "TAKE":
				if curState != "OPEN" && curState != "IN_REVIEW" {
					return app.ErrFindingClosed
				}
				_, err = tx.Exec(ctx, `UPDATE org_findings SET state='IN_REVIEW', assigned_membership_id=$3::uuid, revision=revision+1, updated_at=clock_timestamp() WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.FindingID, member)
				out = map[string]any{"finding_id": in.FindingID, "state": "IN_REVIEW", "revision": rev + 1}
			case "RELEASE":
				if curState != "IN_REVIEW" {
					return app.ErrConflict
				}
				_, err = tx.Exec(ctx, `UPDATE org_findings SET state='OPEN', assigned_membership_id=NULL, revision=revision+1, updated_at=clock_timestamp() WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.FindingID)
				out = map[string]any{"finding_id": in.FindingID, "state": "OPEN", "revision": rev + 1}
			case "CONFIRM", "EXPLAIN", "FALSE_POSITIVE":
				if errV := intel.ValidateFindingDecision(intel.FindingState(curState), authorID.String, member, in.Reason); errV != nil {
					return errV
				}
				nextState := map[string]string{
					"CONFIRM":        "CONFIRMED",
					"EXPLAIN":        "EXPLAINED",
					"FALSE_POSITIVE": "FALSE_POSITIVE",
				}[in.Action]
				_, err = tx.Exec(ctx, `
					UPDATE org_findings
					SET state=$3, decided_by_membership_id=$4::uuid, decision_reason=$5, followup_action=$6, revision=revision+1, updated_at=clock_timestamp()
					WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.FindingID, nextState, member, strings.TrimSpace(in.Reason), in.FollowupAction)
				out = map[string]any{"finding_id": in.FindingID, "state": nextState, "revision": rev + 1}
			default:
				return app.ErrInvalid
			}
			if err != nil {
				return mapPGErr(err)
			}
		}
		if err := commandSave(ctx, tx, org, "find.decide", in.OperationID, org, reqHash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, "find.finding.decided", "finding", org, in.Action)
	})
	return out, replayed, err
}

// ReadFindingSettings answers the limits in use, with the accepted range of
// each one. Revision 0 means that the company never changed them.
func (s *Store) ReadFindingSettings(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string) (map[string]any, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.FindingSettingsReadPolicy(), false, func(tx pgx.Tx) (map[string]any, error) {
		cfg := intel.DefaultFindingSettings()
		stored := intelligence.FindingSettingsRow{ReferenceSource: "OFFICIAL", MissingReadingDays: plan.SilentDays}
		for _, kind := range intel.FindingTypes() {
			stored.Enabled = append(stored.Enabled, string(kind))
		}
		if row, err := intelligence.New(tx).FindingSettings(ctx, org); err == nil {
			stored = row
			cfg = intel.FindingSettings{DuplicateWindowMinutes: int(row.DuplicateWindowMinutes), MaxSpeedKmh: int(row.MaxSpeedKmh), TankTolerancePercent: int(row.TankTolerancePercent),
				OutlierThresholdPercent: int(row.OutlierThresholdPercent), DocQtyTolerancePercent: int(row.DocQuantityTolerancePercent), DocDateToleranceDays: int(row.DocDateToleranceDays),
				PriceThresholdPercent: int(row.PriceThresholdPercent), PriceMinDiffCents: row.PriceMinDiffCents, LateEntryDays: int(row.LateEntryDays)}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		limits := map[string]any{}
		out := map[string]any{"revision": stored.Revision, "reference_source": stored.ReferenceSource, "enabled_types": stored.Enabled, "limits": limits}
		for _, limit := range cfg.Limits() {
			out[limit.Name] = limit.Value
			limits[limit.Name] = map[string]int64{"min": limit.Min, "max": limit.Max}
		}
		// The limit of BR-MAINT-009 judges no record, so it is not one of the
		// finding thresholds.
		out["missing_reading_days"] = stored.MissingReadingDays
		limits["missing_reading_days"] = map[string]int64{"min": plan.MinSilentDays, "max": plan.MaxSilentDays}
		return out, nil
	})
}

func (s *Store) SaveFindingSettings(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.FindingSettingsInput) (map[string]any, bool, error) {
	if !s.ready(true) {
		return nil, false, app.ErrUnavailable
	}
	cfg := intel.FindingSettings{
		DuplicateWindowMinutes:  in.DuplicateWindowMinutes,
		MaxSpeedKmh:             in.MaxSpeedKmh,
		TankTolerancePercent:    in.TankTolerancePercent,
		OutlierThresholdPercent: in.OutlierThresholdPercent,
		DocQtyTolerancePercent:  in.DocQtyTolerancePercent,
		DocDateToleranceDays:    in.DocDateToleranceDays,
		PriceThresholdPercent:   in.PriceThresholdPercent,
		PriceMinDiffCents:       in.PriceMinDiffCents,
	}
	if in.LateEntryDays != nil {
		cfg.LateEntryDays = *in.LateEntryDays
	}
	if err := cfg.Validate(); err != nil {
		return nil, false, app.ErrInvalid
	}
	if d := in.MissingReadingDays; d != nil && (*d < plan.MinSilentDays || *d > plan.MaxSilentDays) {
		return nil, false, app.ErrInvalid
	}
	enabled, err := intel.EnabledFindingTypes(in.EnabledTypes)
	if err != nil {
		return nil, false, app.ErrInvalid
	}
	typesJSON, err := json.Marshal(enabled)
	if err != nil {
		return nil, false, err
	}
	org := scope.OrgID().String()
	reqHash, err := app.HashRequest(in)
	if err != nil {
		return nil, false, err
	}
	var out map[string]any
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.SettingsManagePolicy(), false); err != nil {
			return err
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "find.settings", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		refSrc := "OFFICIAL"
		if in.ReferenceSource != "" {
			refSrc = in.ReferenceSource
		}
		var rev int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO org_finding_settings(org_id,duplicate_window_minutes,max_speed_kmh,tank_tolerance_percent,outlier_threshold_percent,doc_quantity_tolerance_percent,doc_date_tolerance_days,price_threshold_percent,price_min_diff_cents,reference_source,enabled_types_json,late_entry_days,missing_reading_days)
			VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,COALESCE($13::int,7),COALESCE($14::int,30))
			ON CONFLICT(org_id) DO UPDATE SET
			 duplicate_window_minutes=EXCLUDED.duplicate_window_minutes, max_speed_kmh=EXCLUDED.max_speed_kmh,
			 tank_tolerance_percent=EXCLUDED.tank_tolerance_percent, outlier_threshold_percent=EXCLUDED.outlier_threshold_percent,
			 doc_quantity_tolerance_percent=EXCLUDED.doc_quantity_tolerance_percent, doc_date_tolerance_days=EXCLUDED.doc_date_tolerance_days,
			 price_threshold_percent=EXCLUDED.price_threshold_percent, price_min_diff_cents=EXCLUDED.price_min_diff_cents,
			 reference_source=EXCLUDED.reference_source, enabled_types_json=EXCLUDED.enabled_types_json,
			 late_entry_days=COALESCE($13::int,org_finding_settings.late_entry_days),
			 missing_reading_days=COALESCE($14::int,org_finding_settings.missing_reading_days),
			 revision=org_finding_settings.revision+1, updated_at=clock_timestamp()
			WHERE $12::bigint IS NULL OR org_finding_settings.revision=$12
			RETURNING revision`,
			org, cfg.DuplicateWindowMinutes, cfg.MaxSpeedKmh, cfg.TankTolerancePercent, cfg.OutlierThresholdPercent,
			cfg.DocQtyTolerancePercent, cfg.DocDateToleranceDays, cfg.PriceThresholdPercent, cfg.PriceMinDiffCents, refSrc, typesJSON, in.Revision, in.LateEntryDays, in.MissingReadingDays).Scan(&rev); errors.Is(err, pgx.ErrNoRows) {
			return app.ErrConflict
		} else if err != nil {
			return mapPGErr(err)
		}
		out = map[string]any{"revision": rev, "reference_source": refSrc}
		if err := commandSave(ctx, tx, org, "find.settings", in.OperationID, org, reqHash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, "find.settings.updated", "organization", org, refSrc)
	})
	return out, replayed, err
}

func (s *Store) ListAuditEvents(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, q app.AuditQuery) ([]app.AuditEventView, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.AuditReadPolicy(), false, func(tx pgx.Tx) ([]app.AuditEventView, error) {
		if q.Limit < 1 || q.Limit > 100 || q.ActorID != "" && !validUUID(q.ActorID) || q.TargetID != "" && !validUUID(q.TargetID) {
			return nil, app.ErrInvalid
		}
		if q.Category != "" && q.Category != "AUDIT" && q.Category != "SENSITIVE_ACCESS" {
			return nil, app.ErrInvalid
		}
		var from, before pgtype.Timestamptz
		if q.RecordedFrom != "" {
			at, err := orgtime.ParseInstant(q.RecordedFrom)
			if err != nil {
				return nil, app.ErrInvalid
			}
			from = pgtype.Timestamptz{Time: at, Valid: true}
		}
		if q.RecordedBefore != "" {
			at, err := orgtime.ParseInstant(q.RecordedBefore)
			if err != nil || from.Valid && !from.Time.Before(at) {
				return nil, app.ErrInvalid
			}
			before = pgtype.Timestamptz{Time: at, Valid: true}
		}
		// PostgreSQL stores microseconds. For [from,before), ceiling both
		// bounds preserves comparisons with nanosecond instants.
		for _, bound := range []*pgtype.Timestamptz{&from, &before} {
			if bound.Valid {
				bound.Time = bound.Time.Add(time.Microsecond - time.Nanosecond).Truncate(time.Microsecond)
			}
		}
		events, err := intelligence.New(tx).ListScopedAuditEvents(ctx, intelligence.ListScopedAuditEventsParams{
			OrgID: org, ActorID: q.ActorID, Action: q.Action, TargetType: q.TargetType, TargetID: q.TargetID, RowLimit: int32(q.Limit), Category: q.Category, RecordedFrom: from, RecordedBefore: before,
		})
		if err != nil {
			return nil, err
		}
		out := make([]app.AuditEventView, 0, len(events))
		for _, ev := range events {
			kind := audit.OriginOf(ev.Action, ev.ReasonCode)
			// The account of an unattended or platform entry is not its author.
			if kind != audit.PersonOrigin {
				ev.ActorName = ""
			}
			out = append(out, app.AuditEventView{
				ID: ev.ID, Category: ev.Category, Action: ev.Action, ActorID: ev.ActorID, ActorKind: string(kind), ActorName: ev.ActorName,
				TargetType: ev.TargetType, TargetID: ev.TargetID,
				Reason: ev.ReasonCode, OccurredAt: ev.RecordedAt.Time.UTC().Format(time.RFC3339Nano),
			})
		}
		return out, nil
	})
}
