package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	qintel "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/plan"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	reviewdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type ServiceMeter interface {
	ServiceWindowTx(context.Context, pgx.Tx, kernel.OrgScope, fleet.FleetActor, string, string, string) (fleet.ServiceWindow, error)
	RecordEmbedded(context.Context, syncapp.DBTX, kernel.OrgScope, fleet.MeterSource, string, fleet.MeterReadingCommand) (fleet.MeterReadingResult, bool, error)
}

// complianceSubjects is the table of each kind of compliance subject.
var complianceSubjects = map[string]recordTable{"ASSET": assetRecords, "EMPLOYEE": employeeRecords}

// workOrderOrigins is the table of each origin that is a record. A manual work
// order and a request of a driver start in the work order itself.
var workOrderOrigins = map[string]recordTable{"PREVENTIVE_OCCURRENCE": occurrenceRecords, "INCIDENT_REPORT": incidentRecords, "CHECKLIST_RUN": checklistRecords}

func parseDay(raw string) (time.Time, error) {
	return time.Parse("2006-01-02", strings.TrimSpace(raw))
}

// planList is the answer of ListPlans, or the services that it has to read first.
type planList struct {
	plans  []app.PlanView
	comp   []app.ComplianceView
	unread []qintel.OpenServicesRow
}

// ListPlans proves the authority under the lock of the company, which stops its
// writes. So the meters that changed are read between two short proofs.
func (s *Store) ListPlans(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, assetID string) ([]app.PlanView, []app.ComplianceView, error) {
	v, err := s.listPlans(ctx, scope, actor, member, assetID, nil)
	if err == nil && len(v.unread) > 0 {
		var read map[string]*serviceState
		if read, err = s.readServices(ctx, scope, v.unread); err == nil {
			v, err = s.listPlans(ctx, scope, actor, member, assetID, read)
		}
	}
	return v.plans, v.comp, err
}

func (s *Store) listPlans(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, assetID string, read map[string]*serviceState) (planList, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.PlanPolicy(false), false, func(tx pgx.Tx) (planList, error) {
		var res planList
		var err error
		if res.plans, res.unread, err = s.plans(ctx, tx, scope, assetID, read); err != nil || len(res.unread) > 0 {
			return res, err
		}
		items, err := qintel.New(tx).VisibleCompliance(ctx, org)
		if err != nil {
			return planList{}, err
		}
		for _, c := range items {
			if c.State, err = expiryState(c); err != nil {
				return planList{}, err
			}
			res.comp = append(res.comp, app.ComplianceView{
				ID: c.ID, SubjectKind: c.SubjectKind, SubjectID: c.SubjectID, ItemKind: c.ItemKind,
				ExpiryDay: c.ExpiryDay, LeadDays: int(c.LeadDays), State: c.State, DocumentID: c.DocumentID,
				LicenceCategory: c.LicenceCategory, SkipReason: c.SkipReason, Revision: c.Revision,
			})
		}
		return res, nil
	})
}

// expiryState is the state of an expiry on the day of its place. The stored one
// is the state on the day of the record (BR-MAINT-038).
func expiryState(c qintel.VisibleComplianceRow) (string, error) {
	if c.State == string(plan.StateSkipped) || c.State == string(plan.StateDone) {
		return c.State, nil
	}
	if c.Renewed {
		return string(plan.StateDone), nil
	}
	expiry, err := parseDay(c.ExpiryDay)
	if err != nil {
		return "", err
	}
	today, err := parseDay(c.Today)
	if err != nil {
		return "", err
	}
	state, _ := plan.EvaluateCompliance(expiry, today, int(c.LeadDays))
	return string(state), nil
}

func (s *Store) SavePlan(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.SavePlanInput) (map[string]any, bool, error) {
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
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.PlanPolicy(true), false); err != nil {
			return err
		}
		if in.Claim != nil && in.Action != "INSURANCE_CLAIM" {
			return app.ErrInvalid
		}
		if in.Action == "INSURANCE_CLAIM" {
			if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.ClaimPolicy(true), false); err != nil {
				return err
			}
		}
		if (in.Qualification != nil) != (in.Action == "QUALIFICATION_POLICY") {
			return app.ErrInvalid
		}
		if in.OccurrenceID != "" && (!validUUID(in.OccurrenceID) || in.OccurrenceRevision < 1 ||
			(in.Action != "RECOMPUTE" && in.Action != "COMPLETE_OCCURRENCE" && in.Action != "SKIP_OCCURRENCE")) {
			return app.ErrInvalid
		}
		if in.ServiceMeterID != "" && (in.Action != "RECOMPUTE" || !validUUID(in.ServiceMeterID) || in.OccurrenceID == "" || in.ReadingRevision < 1 ||
			in.CurrentOdometerM == nil || in.WindowStartOdoM == nil || in.WindowStartDay == "" || in.EvalDay == "") {
			return app.ErrInvalid
		}
		if in.Qualification != nil {
			if !in.Qualification.Valid() || !validUUID(in.AssetID) || in.PlanID != "" {
				return app.ErrInvalid
			}
			if err := qintel.New(tx).LockQualification(ctx, qintel.LockQualificationParams{OrgID: org, Asset: in.AssetID}); err != nil {
				return err
			}
		}
		switch in.Action {
		case "ENABLE_INSURANCE", "DISABLE_INSURANCE", "INSURANCE_SAVE", "INSURANCE_CLAIM":
			if err := qintel.New(tx).LockTyreWrites(ctx, org); err != nil {
				return err
			}
		}
		if in.Action == "CONFIGURE_DOCUMENT_KIND" || in.Action == "RETIRE_DOCUMENT_KIND" || in.Action == "COMPLIANCE_UPSERT" && in.SubjectKind == "ASSET" {
			if err := qintel.New(tx).LockDocumentKind(ctx, qintel.LockDocumentKindParams{OrgID: org, ItemKind: in.ItemKind}); err != nil {
				return err
			}
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "maint.plan.save", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		switch in.Action {
		case "", "SAVE":
			if !validUUID(in.AssetID) || strings.TrimSpace(in.Name) == "" {
				return app.ErrInvalid
			}
			baseDay, err := parseDay(in.BaselineDay)
			if err != nil {
				return app.ErrInvalid
			}
			evalDay := time.Now().UTC()
			if in.EvalDay != "" {
				evalDay, err = parseDay(in.EvalDay)
				if err != nil {
					return app.ErrInvalid
				}
			}
			if in.DistanceIntervalM != nil {
				var hasOdo bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM org_meters WHERE org_id=$1::uuid AND asset_id=$2::uuid AND kind='ODOMETER' AND removed_at IS NULL)`, org, in.AssetID).Scan(&hasOdo); err != nil {
					return mapPGErr(err)
				}
				if !hasOdo {
					return ErrMeterRequired
				}
			}
			if in.HourIntervalS != nil {
				var hasHour bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM org_meters WHERE org_id=$1::uuid AND asset_id=$2::uuid AND kind='HOUR_METER' AND removed_at IS NULL)`, org, in.AssetID).Scan(&hasHour); err != nil {
					return mapPGErr(err)
				}
				if !hasHour {
					return ErrMeterRequired
				}
			}
			spec := plan.PlanSpec{
				DistanceIntervalM:  in.DistanceIntervalM,
				DistanceLeadM:      in.DistanceLeadM,
				HourIntervalS:      in.HourIntervalS,
				HourLeadS:          in.HourLeadS,
				TimeIntervalDays:   in.TimeIntervalDays,
				TimeIntervalMonths: in.TimeIntervalMonths,
				TimeLeadDays:       in.TimeLeadDays,
				BaselineDay:        baseDay,
				BaselineOdometerM:  in.BaselineOdometerM,
				BaselineHourS:      in.BaselineHourS,
			}
			// The values of the request only have to be valid; the state comes
			// from the meter history below (BR-MAINT-003).
			if _, err := plan.Evaluate(plan.PlanEvalInput{Plan: spec, EvalDay: evalDay, CurrentOdoM: in.CurrentOdometerM, CurrentHourS: in.CurrentHourS}); err != nil {
				return app.ErrInvalid
			}
			var dueDay *time.Time
			if spec.TimeIntervalDays != nil || spec.TimeIntervalMonths != nil {
				d := plan.AddIntervalDay(baseDay, spec.TimeIntervalMonths, spec.TimeIntervalDays)
				dueDay = &d
			}
			rebase := "ACTUAL"
			if in.RebaseRule == "SCHEDULED" {
				rebase = "SCHEDULED"
			}
			planID, _ := s.NewID()
			occID, _ := s.NewID()
			var dueOdo, dueHour *int64
			if spec.DistanceIntervalM != nil && spec.BaselineOdometerM != nil {
				v := *spec.BaselineOdometerM + *spec.DistanceIntervalM
				dueOdo = &v
			}
			if spec.HourIntervalS != nil && spec.BaselineHourS != nil {
				v := *spec.BaselineHourS + *spec.HourIntervalS
				dueHour = &v
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO org_maintenance_plans(org_id,id,operation_id,asset_id,name,distance_interval_m,distance_lead_m,hour_interval_s,hour_lead_s,time_interval_days,time_interval_months,time_lead_days,baseline_day,baseline_odometer_m,baseline_hour_s,rebase_rule,blocking)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
				org, planID, in.OperationID, in.AssetID, strings.TrimSpace(in.Name), in.DistanceIntervalM, in.DistanceLeadM, in.HourIntervalS, in.HourLeadS,
				in.TimeIntervalDays, in.TimeIntervalMonths, in.TimeLeadDays, baseDay, in.BaselineOdometerM, in.BaselineHourS, rebase, in.Blocking); err != nil {
				return mapPGErr(err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO org_maintenance_occurrences(org_id,id,plan_id,asset_id,sequence,state,due_odometer_m,due_hour_s,due_day)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,1,'UPCOMING',$5,$6,$7)`,
				org, occID, planID, in.AssetID, dueOdo, dueHour, dueDay); err != nil {
				return mapPGErr(err)
			}
			state, err := s.refreshService(ctx, tx, scope, planID, serviceCreated)
			if err != nil {
				return err
			}
			out = map[string]any{"plan_id": planID, "occurrence_id": occID, "state": string(state.State), "deciding_trigger": string(state.DecidingTrigger)}
		case "RECOMPUTE", "COMPLETE_OCCURRENCE", "SKIP_OCCURRENCE":
			if !validUUID(in.PlanID) {
				return app.ErrInvalid
			}
			open, err := lockService(ctx, tx, org, in.PlanID)
			if err != nil {
				return mapPGErr(err)
			}
			if in.OccurrenceID != "" && (open.id != in.OccurrenceID || open.revision != in.OccurrenceRevision) {
				return app.ErrConflict
			}
			if in.ServiceMeterID != "" {
				if s.ServiceMeter == nil {
					return app.ErrUnavailable
				}
				window, err := s.ServiceMeter.ServiceWindowTx(ctx, tx, scope, fleet.FleetActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, open.asset, in.ServiceMeterID)
				if errors.Is(err, fleet.ErrNotFound) {
					return app.ErrNotFound
				}
				if err != nil {
					return err
				}
				if window.Revision != in.ReadingRevision || window.StartDay != in.WindowStartDay || window.EndDay != in.EvalDay ||
					window.FromM != strconv.FormatInt(*in.WindowStartOdoM, 10) || window.ToM != strconv.FormatInt(*in.CurrentOdometerM, 10) {
					return app.ErrConflict
				}
			}
			evalDay := time.Now().UTC()
			if in.EvalDay != "" {
				if evalDay, err = parseDay(in.EvalDay); err != nil {
					return app.ErrInvalid
				}
			}
			if in.Action == "RECOMPUTE" {
				if in.WindowStartDay != "" {
					if _, err := parseDay(in.WindowStartDay); err != nil {
						return app.ErrInvalid
					}
				}
				state, err := s.refreshService(ctx, tx, scope, in.PlanID, serviceAsked)
				if err != nil {
					return err
				}
				proj := ""
				if state.ProjectedDueDay != nil {
					proj = state.ProjectedDueDay.Format(time.DateOnly)
				}
				out = map[string]any{"occurrence_id": open.id, "state": string(state.State), "projected_due_day": proj, "deciding_trigger": string(state.DecidingTrigger)}
			} else {
				end := serviceEnd{state: plan.StateDone, day: evalDay, odometerM: in.CurrentOdometerM, hourS: in.CurrentHourS, reason: in.Reason}
				if in.Action == "SKIP_OCCURRENCE" {
					if strings.TrimSpace(in.Reason) == "" {
						return app.ErrInvalid
					}
					end.state = plan.StateSkipped
				}
				if out, err = s.endService(ctx, tx, scope, open, end); err != nil {
					return err
				}
			}
		case "QUALIFICATION_POLICY":
			if err := requireRecords(ctx, tx, org, assetRecords, in.AssetID); err != nil {
				return err
			}
			facts, err := qintel.New(tx).QualificationForLoad(ctx, qintel.QualificationForLoadParams{OrgID: org, Asset: in.AssetID, LoadKind: in.Qualification.Load})
			if err != nil {
				return err
			}
			if !facts.Enabled {
				return ErrControlDisabled
			}
			var prev app.Qualification
			if facts.Policy != "" && json.Unmarshal([]byte(facts.Policy), &prev) != nil {
				return app.ErrUnavailable
			}
			if prev.Revision != in.Qualification.Revision {
				return app.ErrConflict
			}
			policy := *in.Qualification
			policy.Revision++
			out = map[string]any{"asset_id": in.AssetID, "qualification": policy}
		case "COMPLIANCE_TOGGLE_LICENCE":
			enabled := in.LicenceEnabled != nil && *in.LicenceEnabled
			if _, err := tx.Exec(ctx, `
				INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,hold_active,state,reason,actor_membership_id)
				VALUES($1::uuid,$2::uuid,$3::uuid,'POLICY','DRIVER_LICENCE_CONTROL',$4,$5,'Licence expiry control toggled',$6::uuid)
				ON CONFLICT(org_id,id) DO UPDATE SET
				  operation_id=EXCLUDED.operation_id,
				  hold_active=EXCLUDED.hold_active,
				  state=EXCLUDED.state,
				  actor_membership_id=EXCLUDED.actor_membership_id,
				  updated_at=clock_timestamp()`,
				org, org, in.OperationID, enabled, map[bool]string{true: "ENABLED", false: "DISABLED"}[enabled], member); err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"licence_control_enabled": enabled}
		case "CONFIGURE_DOCUMENT_KIND", "RETIRE_DOCUMENT_KIND":
			value, e := changeDocumentKind(ctx, tx, org, in)
			if e != nil {
				return e
			}
			out = value
		case "COMPLIANCE_UPSERT":
			if !validUUID(in.SubjectID) || strings.TrimSpace(in.ItemKind) == "" {
				return app.ErrInvalid
			}
			if in.SubjectKind == "EMPLOYEE" {
				flags, err := qintel.New(tx).QualificationForLoad(ctx, qintel.QualificationForLoadParams{OrgID: org})
				if err != nil {
					return err
				}
				if strings.HasPrefix(in.ItemKind, "TRAINING:") && (!app.ValidCourse(strings.TrimPrefix(in.ItemKind, "TRAINING:")) || in.DocumentID != "" || in.LicenceCategory != "") {
					return app.ErrInvalid
				}
				if !flags.Enabled {
					return ErrControlDisabled
				}
			}
			expDay, err := parseDay(in.ExpiryDay)
			if err != nil {
				return app.ErrInvalid
			}
			lead := in.LeadDays
			if in.SubjectKind == "ASSET" {
				choice, e := qintel.New(tx).DocumentKindChoice(ctx, qintel.DocumentKindChoiceParams{OrgID: org, ItemKind: in.ItemKind})
				if e == nil {
					if !choice.Enabled {
						return ErrControlDisabled
					}
					if lead > 180 || lead < 0 {
						return app.ErrInvalid
					}
					lead = int(choice.LeadDays)
				} else if !errors.Is(e, pgx.ErrNoRows) {
					return e
				}
			}
			if lead <= 0 {
				lead = 30
			} else if lead > 180 {
				return app.ErrInvalid
			}
			evalDay := time.Now().UTC()
			if in.EvalDay != "" {
				if evalDay, err = parseDay(in.EvalDay); err != nil {
					return app.ErrInvalid
				}
			}
			subjects, known := complianceSubjects[in.SubjectKind]
			if !known {
				return app.ErrInvalid
			}
			if err := requireRecords(ctx, tx, org, subjects, in.SubjectID); err != nil {
				return err
			}
			if err := requireRecords(ctx, tx, org, documentRecords, sent(in.DocumentID)...); err != nil {
				return err
			}
			st, _ := plan.EvaluateCompliance(expDay, evalDay, lead)
			id, _ := s.NewID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO org_compliance_items(org_id,id,operation_id,subject_kind,subject_id,item_kind,expiry_day,lead_days,state,document_id,licence_category)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::uuid,$6,$7,$8,$9,$10::uuid,$11)`,
				org, id, in.OperationID, in.SubjectKind, in.SubjectID, in.ItemKind, expDay, lead, string(st), optText(in.DocumentID), in.LicenceCategory); err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"compliance_item_id": id, "state": string(st)}
		case "COMPLIANCE_SKIP":
			if !validUUID(in.ComplianceItemID) || in.OccurrenceRevision < 1 || strings.TrimSpace(in.Reason) == "" {
				return app.ErrInvalid
			}
			if err := requireRecords(ctx, tx, org, complianceRecords, in.ComplianceItemID); err != nil {
				return err
			}
			revision, err := qintel.New(tx).SkipCompliance(ctx, qintel.SkipComplianceParams{OrgID: org, ID: in.ComplianceItemID, Revision: in.OccurrenceRevision, Reason: strings.TrimSpace(in.Reason)})
			if errors.Is(err, pgx.ErrNoRows) {
				return app.ErrConflict
			} else if err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"compliance_item_id": in.ComplianceItemID, "state": string(plan.StateSkipped), "revision": revision}
		case "ENABLE_INSURANCE", "DISABLE_INSURANCE":
			if in.PlanID != "" {
				return app.ErrInvalid
			}
			value, e := changeWorkshopControl(ctx, tx, org, in.Action)
			if e != nil {
				return e
			}
			out = value
		case "INSURANCE_SAVE":
			if err := guardLegacyEntry(ctx, tx, org, "insurance"); err != nil {
				return err
			}
			id := in.PolicyID
			if id == "" {
				id, _ = s.NewID()
			} else if !validUUID(id) {
				return app.ErrInvalid
			}
			vf, err := parseDay(in.ValidFrom)
			if err != nil {
				return app.ErrInvalid
			}
			exp, err := parseDay(in.ExpiryDay)
			if err != nil {
				return app.ErrInvalid
			}
			if exp.Before(vf) || !insuranceLabel(in.PolicyNumber, 80) || !insuranceLabel(in.InsurerName, 160) {
				return app.ErrInvalid
			}
			if len(in.AssetIDs) == 0 {
				choice, err := workshopControl(ctx, qintel.New(tx), org, "insurance")
				if err != nil {
					return err
				}
				if choice == "true" {
					return app.ErrInvalid
				}
			}
			if err := requireRecords(ctx, tx, org, assetRecords, in.AssetIDs...); err != nil {
				return err
			}
			assets := in.AssetIDs
			if assets == nil {
				assets = []string{}
			}
			assetsJSON, _ := json.Marshal(assets)
			if _, err := tx.Exec(ctx, `
				INSERT INTO org_insurance_policies(org_id,id,operation_id,policy_number,insurer_name,valid_from,expiry_day,asset_ids_json,state)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8::jsonb,'ACTIVE')`,
				org, id, in.OperationID, in.PolicyNumber, in.InsurerName, vf, exp, assetsJSON); err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"policy_id": id, "state": "ACTIVE"}
		case "INSURANCE_CLAIM":
			out = map[string]any{"policy_id": in.PolicyID, "claim_state": in.ClaimState}
			if err := coveredClaim(ctx, tx, org, in, out); err != nil {
				return err
			}
			if err := requireRecords(ctx, tx, org, insuranceRecords, in.PolicyID); err != nil {
				return err
			}
			if err := requireRecords(ctx, tx, org, incidentRecords, sent(in.IncidentReportID)...); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE org_insurance_policies SET claim_state=$3, incident_report_id=$4::uuid, revision=revision+1, updated_at=clock_timestamp()
				WHERE org_id=$1::uuid AND id=$2::uuid`,
				org, in.PolicyID, in.ClaimState, optText(in.IncidentReportID)); err != nil {
				return mapPGErr(err)
			}
		default:
			return app.ErrInvalid
		}
		targetID := org
		if in.Qualification != nil {
			targetID = in.AssetID
		}
		if in.PlanID != "" {
			targetID = in.PlanID
		}
		if in.Claim != nil {
			targetID = in.IncidentReportID
		}
		if err := commandSave(ctx, tx, org, "maint.plan.save", in.OperationID, targetID, reqHash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, "maint.plan.saved", "maintenanceplan", targetID, in.Action)
	})
	return out, replayed, err
}

func (s *Store) SaveAssetDocument(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, assetID string, in app.AssetDocumentInput) (app.AssetDocumentView, bool, error) {
	if !s.ready(true) {
		return app.AssetDocumentView{}, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	reqHash, err := app.HashRequest(in)
	if err != nil {
		return app.AssetDocumentView{}, false, err
	}
	var out app.AssetDocumentView
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, assetID, app.AssetDocumentManagePolicy(), false); err != nil {
			return err
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "fleet.asset.doc", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		if in.Action == "DETACH" {
			var cr time.Time
			err := tx.QueryRow(ctx, `
				UPDATE org_asset_document_links SET state='DETACHED', updated_at=clock_timestamp()
				WHERE org_id=$1::uuid AND id=$2::uuid AND asset_id=$3::uuid AND state='ACTIVE'
				RETURNING id::text,asset_id::text,document_id::text,kind,is_cover_photo,state,created_at`,
				org, in.LinkID, assetID).Scan(&out.ID, &out.AssetID, &out.DocumentID, &out.Kind, &out.IsCoverPhoto, &out.State, &cr)
			if err != nil {
				return mapPGErr(err)
			}
			out.CreatedAt = cr.UTC().Format(time.RFC3339Nano)
		} else {
			if !validUUID(in.DocumentID) || strings.TrimSpace(in.Kind) == "" {
				return app.ErrInvalid
			}
			var exp any
			if in.ExpiryDay != "" {
				d, err := parseDay(in.ExpiryDay)
				if err != nil {
					return app.ErrInvalid
				}
				exp = d
			}
			id, _ := s.NewID()
			var cr time.Time
			if err := tx.QueryRow(ctx, `
				INSERT INTO org_asset_document_links(org_id,id,operation_id,asset_id,document_id,kind,expiry_day,is_cover_photo,author_membership_id)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8,$9::uuid)
				RETURNING id::text,asset_id::text,document_id::text,kind,is_cover_photo,state,created_at`,
				org, id, in.OperationID, assetID, in.DocumentID, in.Kind, exp, in.IsCoverPhoto, member).
				Scan(&out.ID, &out.AssetID, &out.DocumentID, &out.Kind, &out.IsCoverPhoto, &out.State, &cr); err != nil {
				return mapPGErr(err)
			}
			out.ExpiryDay = in.ExpiryDay
			out.CreatedAt = cr.UTC().Format(time.RFC3339Nano)
		}
		if err := commandSave(ctx, tx, org, "fleet.asset.doc", in.OperationID, assetID, reqHash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, "fleet.asset.document.saved", "asset", assetID, in.Action)
	})
	return out, replayed, err
}

func workOrderSelectors(ctx context.Context, tx pgx.Tx, org string, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := qintel.New(tx).WorkOrderSelectors(ctx, qintel.WorkOrderSelectorsParams{OrgID: org, OrderIds: ids})
	if err != nil {
		return nil, err
	}
	selectors := make(map[string]string, len(rows))
	for _, row := range rows {
		if !validUUID(row.Selector) || selectors[row.WorkOrderID] != "" {
			return nil, app.ErrUnavailable
		}
		selectors[row.WorkOrderID] = row.Selector
	}
	return selectors, nil
}

// orderApprovals says who is missing on the quote of each order that waits for
// more than one person (BR-MAINT-022, B-BR-EMP-749).
func orderApprovals(ctx context.Context, tx pgx.Tx, org, member string, ids []string) (map[string]*review.Approvals, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := qintel.New(tx).WorkOrderApprovals(ctx, qintel.WorkOrderApprovalsParams{OrgID: org, MemberID: member, OrderIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*review.Approvals, len(rows))
	for _, row := range rows {
		a := &review.Approvals{Required: int(row.Required), OpenToYou: !row.Mine}
		if json.Unmarshal(row.Given, &a.Given) != nil {
			return nil, app.ErrUnavailable
		}
		out[row.WorkOrderID] = a
	}
	return out, nil
}

func lockWorkOrderInvoice(ctx context.Context, tx pgx.Tx, org, member, attached, requested string) error {
	if requested == "" {
		requested = attached
	}
	if requested == "" {
		return nil
	}
	if !validUUID(requested) {
		return app.ErrInvalid
	}
	_, err := qintel.New(tx).LockWorkOrderEvidence(ctx, qintel.LockWorkOrderEvidenceParams{OrgID: org, DocumentID: requested, MemberID: member, AlreadyAttached: requested == attached})
	return mapPGErr(err)
}

func (s *Store) ListWorkOrders(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, forReview, mineOnly bool, page app.OrderHistory) ([]app.WorkOrderView, error) {
	org := scope.OrgID().String()
	policy := app.WorkOrderPolicy(false)
	target := org
	ownTarget := false
	if forReview {
		policy = app.WorkOrderReviewPolicy(false)
	} else if mineOnly {
		policy = app.MaintenanceRequestPolicy()
		target = member
		ownTarget = true
	}
	return withOrgReadTx(ctx, s, scope, actor, member, target, policy, ownTarget, func(tx pgx.Tx) ([]app.WorkOrderView, error) {
		if page.Limit < 1 || page.Limit > 200 {
			return nil, app.ErrUnavailable
		}
		rows, err := qintel.New(tx).WorkOrderHistory(ctx, qintel.WorkOrderHistoryParams{
			OrgID: org, MineOnly: mineOnly, MemberID: member, ForReview: forReview, AssetID: page.AssetID, SupplierID: page.SupplierID,
			WorkOrderID: page.WorkOrderID,
			StateFilter: page.State, PeriodStart: page.Start, PeriodEnd: page.End, BeforeID: page.BeforeID,
			BeforeAt: pgtype.Timestamptz{Time: page.BeforeAt, Valid: page.BeforeID != ""}, RowLimit: int32(page.Limit + 1),
		})
		if err != nil {
			return nil, err
		}
		money := func(n pgtype.Int8) *int64 {
			if !n.Valid {
				return nil
			}
			return &n.Int64
		}
		out := make([]app.WorkOrderView, 0, len(rows))
		var quoted []string
		for _, v := range rows {
			if !v.CreatedAt.Valid || !v.Number.Valid {
				return nil, app.ErrUnavailable
			}
			w := app.WorkOrderView{ID: v.ID, Number: v.Number.Int64, CreatedAt: v.CreatedAt.Time.UTC(), AssetID: v.AssetID, Kind: v.Kind, OriginKind: v.OriginKind, OriginID: v.OriginID, Description: v.Description, State: v.State,
				RequesterID: v.RequesterID, ReviewerID: v.ReviewerID, SelectedQuoteCents: money(v.SelectedQuoteCents), ApprovedCents: money(v.ApprovedCents), TolerancePercent: int(v.TolerancePercent), PartsCents: v.PartsCents, ServiceCents: v.ServiceCents, DiscountCents: v.DiscountCents, PaidCents: money(v.PaidCents), ArithmeticMismatch: v.ArithmeticMismatch, ExpenseID: v.ExpenseID, HoldOpen: v.HoldOpen, AfterTheFact: v.AfterTheFact, Revision: v.Revision, Reason: v.Reason, InvoiceRequired: v.InvoiceRequired, InvoiceDocumentID: v.InvoiceDocumentID, SupplierID: v.SupplierID, OccurrenceRecalculated: v.OccurrenceRecalculated}
			if v.Comparison != "" && !mineOnly {
				if json.Unmarshal([]byte(v.Comparison), &w.Comparison) != nil {
					return nil, app.ErrUnavailable
				}
			}
			if v.Quotes != "" && json.Unmarshal([]byte(v.Quotes), &w.Quotes) != nil {
				return nil, app.ErrUnavailable
			}
			if v.QuoteValidUntil.Valid {
				w.QuoteValidUntil = v.QuoteValidUntil.Time.Format(time.DateOnly)
			}
			if json.Unmarshal(v.LinesJson, &w.Lines) != nil {
				return nil, app.ErrUnavailable
			}
			if mineOnly {
				w.InvoiceDocumentID, w.SupplierID = "", ""
				for i := range w.Lines {
					w.Lines[i].PartCode, w.Lines[i].PartUnit = "", ""
				}
			}
			if w.State == "QUOTED" {
				quoted = append(quoted, w.ID)
			}
			out = append(out, w)
		}
		if !mineOnly && !forReview {
			if err := componentLines(ctx, tx, org, out); err != nil {
				return nil, err
			}
		}
		selectors, err := workOrderSelectors(ctx, tx, org, quoted)
		if err != nil {
			return nil, err
		}
		var approvals map[string]*review.Approvals
		if !mineOnly {
			if approvals, err = orderApprovals(ctx, tx, org, member, quoted); err != nil {
				return nil, err
			}
		}
		for i := range out {
			w := &out[i]
			w.SelectorID = selectors[w.ID]
			w.QuoteRequired = w.State == "REQUESTED" || w.State == "QUOTED" && w.SelectorID == ""
			if a := approvals[w.ID]; a != nil && !w.QuoteRequired {
				a.OpenToYou = a.OpenToYou && member != w.RequesterID && member != w.SelectorID
				w.Approvals = a
			}
			if mineOnly {
				w.SelectorID = ""
			}
		}
		return out, nil
	})
}

// orderQuotes are the quotes of one decision: the compared proposals, with the
// chosen one marked, or the single quote of the request.
func orderQuotes(in app.SaveWorkOrderInput, supplier string, until pgtype.Date) ([]qintel.RecordQuoteParams, error) {
	if in.Comparison == nil {
		return []qintel.RecordQuoteParams{{Selected: true, SupplierID: supplier, TotalCents: *in.SelectedQuoteCents, ValidUntil: until}}, nil
	}
	out := make([]qintel.RecordQuoteParams, len(in.Comparison.Offers))
	for k, offer := range in.Comparison.Offers {
		day, err := parseDay(offer.ValidUntil)
		if err != nil {
			return nil, app.ErrInvalid
		}
		raw, err := json.Marshal(offer)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		out[k] = qintel.RecordQuoteParams{Selected: offer.SupplierID == in.SupplierID, SupplierID: offer.SupplierID,
			TotalCents: offer.PartsCents + offer.LaborCents, ValidUntil: pgtype.Date{Time: day, Valid: true}, Offer: raw}
	}
	return out, nil
}

func (s *Store) SaveWorkOrder(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.SaveWorkOrderInput) (map[string]any, bool, error) {
	if !s.ready(true) {
		return nil, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	reqHash, err := app.HashRequest([]any{member, in})
	if err != nil {
		return nil, false, err
	}
	var out map[string]any
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.WorkOrderPolicy(true), false); err != nil {
			return err
		}
		if (in.Tyre != nil) != (in.Action == "TYRE_EVENT") || (in.ComponentEvent != nil) != (in.Action == "COMPONENT_EVENT") {
			return app.ErrInvalid
		}
		switch in.Action {
		case "ENABLE_TYRES", "DISABLE_TYRES", "ENABLE_COMPONENTS", "DISABLE_COMPONENTS", "ENABLE_PARTS", "DISABLE_PARTS", "PART_MOVEMENT", "TYRE_EVENT", "COMPONENT_EVENT", "COMPONENT_SAVE":
			if err := qintel.New(tx).LockTyreWrites(ctx, org); err != nil {
				return err
			}
		case "COMPLETE":
			for _, line := range in.Lines {
				if line.PartCode == "" {
					continue
				}
				if err := qintel.New(tx).LockTyreWrites(ctx, org); err != nil {
					return err
				}
				break
			}
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "maint.wo.save", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		if c := in.Comparison; c != nil {
			if in.ValidateComparison("") != nil {
				return app.ErrInvalid
			}
			ids := make([]string, len(c.Offers))
			for k, v := range c.Offers {
				ids[k] = v.SupplierID
			}
			facts, e := qintel.New(tx).CheckWorkshopOffers(ctx, qintel.CheckWorkshopOffersParams{OrgID: org, Suppliers: ids})
			if e != nil {
				return e
			}
			if int(facts.Bidders) != len(ids) || in.ValidateComparison(facts.Today) != nil {
				return app.ErrInvalid
			}
		}
		switch in.Action {
		case "ENABLE_TYRES", "DISABLE_TYRES", "ENABLE_COMPONENTS", "DISABLE_COMPONENTS", "ENABLE_PARTS", "DISABLE_PARTS":
			value, e := changeWorkshopControl(ctx, tx, org, in.Action)
			if e != nil {
				return e
			}
			out = value
		case "TYRE_EVENT", "COMPONENT_EVENT":
			res, e := s.recordTyre(ctx, tx, org, in)
			if e != nil {
				return e
			}
			out = res
		case "COMPONENT_SAVE":
			if e := legacyComponent(ctx, tx, org, &in); e != nil {
				return e
			}
			if err := requireRecords(ctx, tx, org, assetRecords, sent(in.AssetID)...); err != nil {
				return err
			}
			if err := requireRecords(ctx, tx, org, workOrderRecords, sent(in.WorkOrderID)...); err != nil {
				return err
			}
			compID := in.ComponentID
			if compID == "" {
				compID, _ = s.NewID()
				if _, err := tx.Exec(ctx, `
					INSERT INTO org_fleet_components(org_id,id,operation_id,asset_id,kind,serial_number,position,state,installed_at,installed_meter_value,work_order_id,reason)
					VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,'INSTALLED',clock_timestamp(),$8,$9::uuid,$10)`,
					org, compID, in.OperationID, optText(in.AssetID), in.ComponentKind, in.SerialNumber, in.Position, in.MeterValue, optText(in.WorkOrderID), in.Reason); err != nil {
					return mapPGErr(err)
				}
			} else {
				if err := requireRecords(ctx, tx, org, componentRecords, compID); err != nil {
					return err
				}
				// The revision is optional; a stale one changes nothing.
				tag, err := tx.Exec(ctx, qintel.UpdateLegacyComponent,
					org, compID, in.ComponentState, in.MeterValue, in.Reason, in.Revision)
				if err != nil {
					return mapPGErr(err)
				}
				if tag.RowsAffected() != 1 {
					return app.ErrConflict
				}
			}
			out = map[string]any{"component_id": compID, "serial_number": in.SerialNumber, "state": in.ComponentState}
		case "PART_MOVEMENT":
			if err := guardLegacyEntry(ctx, tx, org, "parts"); err != nil {
				return err
			}
			res, err := s.receivePart(ctx, tx, org, in)
			if err != nil {
				return err
			}
			out = res
		case "", "CREATE":
			if !validUUID(in.AssetID) || strings.TrimSpace(in.Description) == "" {
				return app.ErrInvalid
			}
			kind := in.Kind
			if kind == "" {
				kind = "CORRECTIVE"
			}
			// BR-MAINT-018: an inspection is a service of a plan, not a kind of order.
			if kind != "CORRECTIVE" && kind != "PREVENTIVE" {
				return app.ErrInvalid
			}
			originKind := in.OriginKind
			if originKind == "" {
				originKind = "MANUAL"
			}
			if in.OriginID != "" {
				origins, recorded := workOrderOrigins[originKind]
				if !recorded {
					return app.ErrInvalid
				}
				if err := requireRecords(ctx, tx, org, origins, in.OriginID); err != nil {
					return err
				}
			}
			// BR-MAINT-016: the lock lets two requests about one report see each other.
			if originKind == "INCIDENT_REPORT" && in.OriginID != "" {
				queries := qintel.New(tx)
				if err := queries.LockReportedDefect(ctx, qintel.LockReportedDefectParams{OrgID: org, IncidentID: in.OriginID}); err != nil {
					return mapPGErr(err)
				}
				open, err := queries.OpenOrderOfReport(ctx, qintel.OpenOrderOfReportParams{OrgID: org, IncidentID: in.OriginID, AssetID: in.AssetID})
				if err == nil {
					out = map[string]any{"work_order_id": open.ID, "number": open.Number, "state": open.State, "revision": open.Revision, "attached": true}
					break
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return mapPGErr(err)
				}
			}
			tol := 10
			if in.TolerancePercent != nil {
				tol = *in.TolerancePercent
				if tol < 0 || tol > 30 {
					return app.ErrInvalid
				}
			}
			id, _ := s.NewID()
			var num int64
			if err := tx.QueryRow(ctx, `
				INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,origin_kind,origin_id,supplier_id,description,state,requester_membership_id,tolerance_percent,invoice_required,after_the_fact)
				VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7::uuid,$8::uuid,$9,'REQUESTED',$10::uuid,$11,$12,$13)
				RETURNING number`,
				org, id, in.OperationID, in.AssetID, kind, originKind, optText(in.OriginID), optText(in.SupplierID), strings.TrimSpace(in.Description), member, tol, in.InvoiceRequired, in.AfterTheFact).Scan(&num); err != nil {
				return mapPGErr(err)
			}
			out = map[string]any{"work_order_id": id, "number": num, "state": "REQUESTED", "revision": 1}
		default:
			if !validUUID(in.WorkOrderID) || in.Revision == nil {
				return app.ErrInvalid
			}
			var state, reqMember, assetID string
			var rev, approvedCents int64
			var appPtr *int64
			var tol int
			var holdOpen, invReq, afterFact bool
			var invDoc pgtype.Text
			var createdAt, startedAt, completedAt, holdStart, holdEnd pgtype.Timestamptz
			var originID pgtype.Text
			var originKind string
			err := tx.QueryRow(ctx, `
				SELECT asset_id::text, state, revision, requester_membership_id::text, approved_cents, tolerance_percent, hold_open, invoice_required, COALESCE(invoice_document_id::text,''), completed_at, origin_kind, COALESCE(origin_id::text,''), created_at, started_at, hold_started_at, hold_ended_at, after_the_fact
				FROM org_work_orders WHERE org_id=$1::uuid AND id=$2::uuid FOR UPDATE`, org, in.WorkOrderID).
				Scan(&assetID, &state, &rev, &reqMember, &appPtr, &tol, &holdOpen, &invReq, &invDoc, &completedAt, &originKind, &originID, &createdAt, &startedAt, &holdStart, &holdEnd, &afterFact)
			if err != nil {
				return mapPGErr(err)
			}
			if rev != *in.Revision {
				return app.ErrConflict
			}
			if appPtr != nil {
				approvedCents = *appPtr
			}
			if in.OccurredAt != "" && in.Action != "START" && in.Action != "START_HOLD" && in.Action != "COMPLETE" && in.Action != "RELEASE_HOLD" {
				return app.ErrInvalid
			}
			switch in.Action {
			case "QUOTE":
				if in.SelectedQuoteCents == nil {
					return ErrQuoteRequired
				}
				if *in.SelectedQuoteCents < 0 || *in.SelectedQuoteCents > 1000000000000 {
					return app.ErrInvalid
				}
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateQuoted) {
					return app.ErrConflict
				}
				var validDay pgtype.Date
				if in.QuoteValidUntil != "" {
					d, err := parseDay(in.QuoteValidUntil)
					if err != nil {
						return app.ErrInvalid
					}
					validDay = pgtype.Date{Time: d, Valid: true}
				}
				queries := qintel.New(tx)
				if err := queries.KeepEarlierQuote(ctx, qintel.KeepEarlierQuoteParams{OrgID: org, WorkOrderID: in.WorkOrderID}); err != nil {
					return mapPGErr(err)
				}
				var supplier string
				if err := tx.QueryRow(ctx, `UPDATE org_work_orders SET state='QUOTED', reviewer_membership_id=NULL, reason='', selected_quote_cents=$3, quote_valid_until=$4, supplier_id=COALESCE($5::uuid,supplier_id), revision=revision+1 WHERE org_id=$1::uuid AND id=$2::uuid RETURNING COALESCE(supplier_id::text,'')`,
					org, in.WorkOrderID, *in.SelectedQuoteCents, validDay, optText(in.SupplierID)).Scan(&supplier); err != nil {
					return mapPGErr(err)
				}
				quotes, errQuotes := orderQuotes(in, supplier, validDay)
				if errQuotes != nil {
					return errQuotes
				}
				for k, quote := range quotes {
					quote.OrgID, quote.WorkOrderID, quote.OrderRevision, quote.Position, quote.MemberID = org, in.WorkOrderID, rev+1, int16(k+1), member
					if err := queries.RecordQuote(ctx, quote); err != nil {
						return mapPGErr(err)
					}
				}
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "QUOTED", "revision": rev + 1}
			case "APPROVE_DIRECT":
				// BR-MAINT-023 defaults to zero (disabled). A client never
				// supplies an organization's approval ceiling.
				return ErrControlDisabled
			case "SCHEDULE":
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateScheduled) {
					return app.ErrConflict
				}
				_, err = tx.Exec(ctx, `UPDATE org_work_orders SET state='SCHEDULED', scheduled_at=clock_timestamp(), revision=revision+1 WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.WorkOrderID)
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "SCHEDULED", "revision": rev + 1}
			case "START":
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateInExecution) {
					return app.ErrConflict
				}
				step, err := orderMoment(ctx, tx, org, assetID, in.OccurredAt, stepAfter(createdAt, afterFact, holdEnd, completedAt))
				if err != nil {
					return err
				}
				if err := startHold(ctx, tx, org, in.WorkOrderID, string(plan.WOStateInExecution), step.at); err != nil {
					return err
				}
				if err := s.treatReport(ctx, tx, scope, actor, member, in.WorkOrderID); err != nil {
					return err
				}
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "IN_EXECUTION", "hold_open": true, "revision": rev + 1}
			case "START_HOLD":
				// BR-MAINT-033: the asset is handed over before the execution, or
				// comes back after a release while a part was awaited.
				switch plan.WorkOrderState(state) {
				case plan.WOStateRequested, plan.WOStateQuoted, plan.WOStateApproved, plan.WOStateScheduled, plan.WOStateInExecution:
				default:
					return app.ErrConflict
				}
				if holdOpen {
					return app.ErrConflict
				}
				step, err := orderMoment(ctx, tx, org, assetID, in.OccurredAt, stepAfter(createdAt, afterFact, holdEnd))
				if err != nil {
					return err
				}
				if out, err = holdAnswer(ctx, tx, org, in.WorkOrderID, state, rev+1); err != nil {
					return err
				}
				if err := startHold(ctx, tx, org, in.WorkOrderID, state, step.at); err != nil {
					return err
				}
				out["hold_open"] = true
			case "COMPLETE":
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateCompleted) {
					return app.ErrConflict
				}
				if err := lockWorkOrderInvoice(ctx, tx, org, member, invDoc.String, in.InvoiceDocumentID); err != nil {
					return err
				}
				if len(in.Lines) == 0 || in.PaidCents == nil {
					return app.ErrInvalid
				}
				// Keep the original command immutable for retries.
				in.Lines = append([]app.WorkOrderLineInput(nil), in.Lines...)
				if err := issueOrderParts(ctx, tx, org, in.WorkOrderID, in.Lines); err != nil {
					return err
				}
				// A restart can revise the work, but an issued part is already
				// out of inventory. Keep the exact original line without issuing it again.
				if completedAt.Valid {
					previous, e := qintel.New(tx).OrderExecution(ctx, qintel.OrderExecutionParams{OrgID: org, OrderID: in.WorkOrderID})
					if e != nil {
						return mapPGErr(e)
					}
					var prior []app.WorkOrderLineInput
					if json.Unmarshal(previous.LinesJson, &prior) != nil {
						return app.ErrUnavailable
					}
					for _, line := range prior {
						if line.PartCode != "" {
							in.Lines = append(in.Lines, line)
						}
					}
				}
				var lines []plan.WorkOrderLine
				for _, l := range in.Lines {
					lines = append(lines, plan.WorkOrderLine{Kind: plan.LineKind(l.Kind), QuantityMilli: l.QuantityMilli, UnitPriceMilli: l.UnitPriceMilli, InvoicedCents: l.LineTotalCents, IssuedStock: l.PartCode != ""})
				}
				paid := int64(0)
				if in.PaidCents != nil {
					paid = *in.PaidCents
				}
				rec, errRec := plan.EvaluateWorkOrder(lines, approvedCents, tol, in.DiscountCents, paid)
				if errRec != nil {
					return app.ErrInvalid
				}
				step, err := orderMoment(ctx, tx, org, assetID, in.OccurredAt, startedAt)
				if err != nil {
					return err
				}
				readings, missing, err := s.orderReading(ctx, tx, scope, actor, member, assetID, step, in)
				if err != nil {
					return err
				}
				linesRaw, _ := json.Marshal(in.Lines)
				_, err = tx.Exec(ctx, `
					UPDATE org_work_orders
					SET state='COMPLETED', lines_json=$3::jsonb, parts_cents=$4, service_cents=$5, discount_cents=$6, paid_cents=$7, arithmetic_mismatch=$8, invoice_document_id=COALESCE($9::uuid,invoice_document_id), completed_at=$10, completion_reading_missing=$11, revision=revision+1
					WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.WorkOrderID, linesRaw, rec.PartsCentavos, rec.ServiceCentavos, in.DiscountCents, paid, rec.ArithmeticMismatch, optText(in.InvoiceDocumentID), step.at, missing)
				if err != nil {
					return mapPGErr(err)
				}
				if originKind == "PREVENTIVE_OCCURRENCE" {
					if err := s.endServiceOfOrder(ctx, tx, scope, assetID, originID.String, step.at); err != nil {
						return mapPGErr(err)
					}
				}
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "COMPLETED", "parts_cents": rec.PartsCentavos, "service_cents": rec.ServiceCentavos, "arithmetic_mismatch": rec.ArithmeticMismatch, "readings": readings, "revision": rev + 1}
			case "RELEASE_HOLD":
				if !holdOpen {
					return app.ErrConflict
				}
				step, err := orderMoment(ctx, tx, org, assetID, in.OccurredAt, holdStart)
				if err != nil {
					return err
				}
				readings, missing, err := s.orderReading(ctx, tx, scope, actor, member, assetID, step, in)
				if err != nil {
					return err
				}
				if out, err = holdAnswer(ctx, tx, org, in.WorkOrderID, state, rev+1); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE org_work_orders SET hold_open=false, hold_ended_at=$3, hold_reading_missing=$4, revision=revision+1 WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.WorkOrderID, step.at, missing); err != nil {
					return mapPGErr(err)
				}
				out["hold_open"], out["readings"] = false, readings
			case "CLOSE":
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateClosed) {
					return app.ErrConflict
				}
				if holdOpen {
					return app.ErrHoldOpen
				}
				if err := lockWorkOrderInvoice(ctx, tx, org, member, invDoc.String, in.InvoiceDocumentID); err != nil {
					return err
				}
				if invReq && invDoc.String == "" && in.InvoiceDocumentID == "" {
					return app.ErrInvoiceRequired
				}
				var lines []plan.WorkOrderLine
				execution, e := qintel.New(tx).OrderExecution(ctx, qintel.OrderExecutionParams{OrgID: org, OrderID: in.WorkOrderID})
				if e != nil {
					return mapPGErr(e)
				}
				paidCents, discountCents := execution.PaidCents, execution.DiscountCents
				var decoded []app.WorkOrderLineInput
				if json.Unmarshal(execution.LinesJson, &decoded) != nil {
					return app.ErrUnavailable
				}
				for _, l := range decoded {
					lines = append(lines, plan.WorkOrderLine{Kind: plan.LineKind(l.Kind), QuantityMilli: l.QuantityMilli, UnitPriceMilli: l.UnitPriceMilli, InvoicedCents: l.LineTotalCents, IssuedStock: l.PartCode != ""})
				}
				rec, errRec := plan.EvaluateWorkOrder(lines, approvedCents, tol, discountCents, paidCents)
				if errRec != nil {
					return app.ErrInvalid
				}
				if appPtr != nil && rec.OverrunExceeded {
					return app.ErrOverrunDenied
				}
				compTime := time.Now().UTC()
				if completedAt.Valid {
					compTime = completedAt.Time.UTC()
				}
				unit, centre, err := assetPlace(ctx, tx, org, assetID, compTime)
				if err != nil {
					return err
				}
				day, month, err := localDay(ctx, tx, org, unit, compTime)
				if err != nil {
					return err
				}
				if err := requireOpenMonth(ctx, tx, org, month); err != nil {
					return err
				}
				expID, _ := s.NewID()
				if _, err := tx.Exec(ctx, `UPDATE org_work_orders SET state='CLOSED', expense_id=$3::uuid, invoice_document_id=COALESCE($4::uuid,invoice_document_id), closed_at=clock_timestamp(), revision=revision+1 WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.WorkOrderID, expID, optText(in.InvoiceDocumentID)); err != nil {
					return mapPGErr(err)
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO org_operating_cost_entries(org_id,id,origin_kind,source_id,work_order_id,asset_id,unit_id,cost_centre_id,category,operating_cost,paid_centavos,company_centavos,reporting_day,occurred_at,review_state)
					VALUES($1::uuid,$2::uuid,'WORK_ORDER',$3::uuid,$3::uuid,$4::uuid,$5::uuid,$6::uuid,'MAINTENANCE',true,$7,$7,$8::date,$9,'APPROVED')`,
					org, expID, in.WorkOrderID, assetID, optText(unit), optText(centre), paidCents, day, compTime); err != nil {
					return mapPGErr(err)
				}
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "CLOSED", "expense_id": expID, "recognized_expense_cents": paidCents, "revision": rev + 1}
			case "CANCEL":
				if !plan.CanTransitionWorkOrder(plan.WorkOrderState(state), plan.WOStateCancelled) || strings.TrimSpace(in.Reason) == "" {
					return app.ErrConflict
				}
				_, err = tx.Exec(ctx, `UPDATE org_work_orders SET state='CANCELLED', hold_open=false, hold_ended_at=CASE WHEN hold_open THEN clock_timestamp() ELSE hold_ended_at END, reason=$3, revision=revision+1 WHERE org_id=$1::uuid AND id=$2::uuid`,
					org, in.WorkOrderID, in.Reason)
				out = map[string]any{"work_order_id": in.WorkOrderID, "state": "CANCELLED", "revision": rev + 1}
			default:
				return app.ErrInvalid
			}
			if err != nil {
				return mapPGErr(err)
			}
		}
		target := org
		if id, ok := out["work_order_id"].(string); ok {
			target = id
		}
		if in.Action == "TYRE_EVENT" || in.Action == "COMPONENT_EVENT" {
			target = out["component_id"].(string)
		}
		if in.Action == "QUOTE" {
			out["selector_membership_id"] = member
			if in.Comparison != nil {
				chosen := *in.Comparison
				chosen.Selected = in.SupplierID
				chosen.Revision = *in.Revision + 1
				out["comparison"] = chosen
			}
		}
		if err := commandSave(ctx, tx, org, "maint.wo.save", in.OperationID, target, reqHash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, "maint.workorder.updated", "workorder", target, in.Action)
	})
	return out, replayed, err
}

func (s *Store) ReviewWorkOrder(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.ReviewWorkOrderInput) (app.WorkOrderView, bool, error) {
	if !s.ready(true) {
		return app.WorkOrderView{}, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	reqHash, err := app.HashRequest([]any{member, in})
	if err != nil {
		return app.WorkOrderView{}, false, err
	}
	if !validUUID(in.WorkOrderID) {
		return app.WorkOrderView{}, false, app.ErrInvalid
	}
	var out app.WorkOrderView
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.WorkOrderReviewPolicy(true), false); err != nil {
			return err
		}
		if raw, hit, err := commandCheck(ctx, tx, org, "maint.wo.review", in.OperationID, reqHash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		var reqMember, state string
		var rev int64
		var quoteCents *int64
		var validUntil pgtype.Date
		if err := tx.QueryRow(ctx, `SELECT requester_membership_id::text,state,revision,selected_quote_cents,quote_valid_until FROM org_work_orders WHERE org_id=$1::uuid AND id=$2::uuid FOR UPDATE`, org, in.WorkOrderID).
			Scan(&reqMember, &state, &rev, &quoteCents, &validUntil); err != nil {
			return mapPGErr(err)
		}
		if rev != in.Revision {
			return app.ErrConflict
		}
		var validPtr *time.Time
		if validUntil.Valid {
			t := validUntil.Time
			validPtr = &t
		}
		selectors, err := workOrderSelectors(ctx, tx, org, []string{in.WorkOrderID})
		if err != nil {
			return err
		}
		selector := selectors[in.WorkOrderID]
		// A second membership or a merged employee cannot evade the
		// separation between the requester, quote selector and reviewer.
		samePerson, err := qintel.New(tx).ReviewerIsWorkOrderOriginator(ctx, qintel.ReviewerIsWorkOrderOriginatorParams{
			OrgID: org, Reviewer: member, Originators: []string{reqMember, selector},
		})
		if err != nil {
			return err
		}
		if samePerson {
			return plan.ErrSelfApproval
		}
		if free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, in.WorkOrderID, reqMember, selector); err != nil {
			return err
		} else if !free {
			return plan.ErrSelfApproval
		}
		decision := plan.QuoteReview{State: plan.WorkOrderState(state), Requester: reqMember, Selector: selector, Reviewer: member,
			Selected: quoteCents, Approved: in.ApprovedCents, ValidUntil: validPtr, Decision: in.Decision, Reason: in.Reason}
		nextState, err := decision.Decide(time.Now().UTC())
		switch {
		case errors.Is(err, plan.ErrInvalidInput):
			return app.ErrInvalid
		case errors.Is(err, plan.ErrStateTransition):
			return app.ErrConflict
		case errors.Is(err, plan.ErrQuoteRequired):
			return ErrQuoteRequired
		case err != nil:
			return err
		}
		var approved *int64
		if nextState == plan.WOStateApproved {
			last, err := s.approveQuote(ctx, tx, scope, actor, member, reqMember, selector, *quoteCents, in)
			if err != nil {
				return err
			}
			if !last {
				if err := scanWorkOrder(tx.QueryRow(ctx, `SELECT `+workOrderAnswer+` FROM org_work_orders WHERE org_id=$1::uuid AND id=$2::uuid`, org, in.WorkOrderID), &out); err != nil {
					return mapPGErr(err)
				}
				approvals, err := orderApprovals(ctx, tx, org, member, []string{in.WorkOrderID})
				if err != nil {
					return err
				}
				out.Approvals = approvals[in.WorkOrderID]
				return commandSave(ctx, tx, org, "maint.wo.review", in.OperationID, in.WorkOrderID, reqHash, out)
			}
			approved = quoteCents
		}
		if err := scanWorkOrder(tx.QueryRow(ctx, `
			UPDATE org_work_orders SET state=$3::text, reviewer_membership_id=$4::uuid, approved_cents=COALESCE($5,approved_cents), reason=$6,
				hold_open=hold_open AND $3::text<>'REJECTED', hold_ended_at=CASE WHEN hold_open AND $3::text='REJECTED' THEN clock_timestamp() ELSE hold_ended_at END, revision=revision+1
			WHERE org_id=$1::uuid AND id=$2::uuid
			RETURNING `+workOrderAnswer,
			org, in.WorkOrderID, nextState, member, approved, in.Reason), &out); err != nil {
			return mapPGErr(err)
		}
		out.QuoteRequired = nextState == plan.WOStateQuoted
		if err := commandSave(ctx, tx, org, "maint.wo.review", in.OperationID, in.WorkOrderID, reqHash, out); err != nil {
			return err
		}
		if nextState == plan.WOStateApproved {
			return nil // approveQuote recorded it
		}
		return s.appendAudit(ctx, tx, scope, actor, member, orderReviewed, "workorder", in.WorkOrderID, in.Decision)
	})
	return out, replayed, err
}

// treatReport moves the report of an order to IN_TREATMENT when its service
// starts, with the order as the reason (BR-MAINT-015).
func (s *Store) treatReport(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, member, order string) error {
	if s.Reports == nil {
		return nil
	}
	origin, err := qintel.New(tx).ReportOfOrder(ctx, qintel.ReportOfOrderParams{OrgID: scope.OrgID().String(), WorkOrderID: order})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return mapPGErr(err)
	}
	operation, err := s.NewID()
	if err != nil {
		return app.ErrUnavailable
	}
	return s.Reports.TreatReportTx(ctx, tx, scope, actor.AccountID, member, origin.ReportID, operation, "Ordem de serviço nº "+strconv.FormatInt(origin.Number.Int64, 10)+" iniciada.")
}

const orderReviewed = "maint.workorder.reviewed"

// workOrderAnswer are the columns of the answer of a decision.
const workOrderAnswer = `id::text,number,asset_id::text,kind,origin_kind,COALESCE(origin_id::text,''),description,state,
	requester_membership_id::text,COALESCE(reviewer_membership_id::text,''),selected_quote_cents,approved_cents,tolerance_percent,revision,reason,invoice_required`

func scanWorkOrder(row pgx.Row, out *app.WorkOrderView) error {
	return row.Scan(&out.ID, &out.Number, &out.AssetID, &out.Kind, &out.OriginKind, &out.OriginID, &out.Description, &out.State,
		&out.RequesterID, &out.ReviewerID, &out.SelectedQuoteCents, &out.ApprovedCents, &out.TolerancePercent, &out.Revision, &out.Reason, &out.InvoiceRequired)
}

// approveQuote gives one approval of the selected quote by the engine of every
// cost (EDR-012, BR-REV-008). False keeps the order waiting for another person,
// who has no part in the order nor in an earlier approval of this quote.
func (s *Store) approveQuote(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, member, requester, selector string, amount int64, in app.ReviewWorkOrderInput) (bool, error) {
	// A quote selected before 000701 exists only on the locked order.
	// Anchor it before the first approval, while its revision still matches
	// the order. A later workshop hold changes only the order revision.
	queries := qintel.New(tx)
	org := scope.OrgID().String()
	if err := queries.KeepEarlierQuote(ctx, qintel.KeepEarlierQuoteParams{OrgID: org, WorkOrderID: in.WorkOrderID}); err != nil {
		return false, mapPGErr(err)
	}
	version, err := queries.WorkOrderQuoteVersion(ctx, qintel.WorkOrderQuoteVersionParams{OrgID: org, WorkOrderID: in.WorkOrderID})
	if err != nil {
		return false, mapPGErr(err)
	}
	source := review.ApprovalSource{Kind: review.WorkOrderApproval, ID: in.WorkOrderID, Revision: version, Sequence: version + 1, Amount: amount}
	allowed, err := reviewpg.Levels{}.AllowedTx(ctx, tx, scope, source, func(people []string) (bool, error) {
		return accesspg.SettleDelegationsTx(ctx, tx, scope, in.WorkOrderID, append(people, requester, selector)...)
	})
	if err != nil {
		return false, mapPGErr(err)
	}
	operation, err := s.recordAudit(ctx, tx, scope, actor, orderReviewed, "workorder", in.WorkOrderID, in.Decision)
	if err != nil {
		return false, err
	}
	last, err := reviewpg.Levels{}.ApproveTx(ctx, tx, scope, source, member, operation, in.Reason, []byte("{}"), allowed)
	if errors.Is(err, reviewdomain.ErrSelfApproval) || errors.Is(err, permission.ErrPermissionDenied) {
		return false, plan.ErrSelfApproval
	}
	return last, mapPGErr(err)
}

var _ = errors.Is
