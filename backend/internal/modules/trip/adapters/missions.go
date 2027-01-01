package adapters

import (
	"context"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/mission"
	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MissionTargetType is the audit target vocabulary of a mission.
const MissionTargetType = "trip_mission"

var missionActions = map[app.MissionCommandKind]string{
	app.MissionCreate:         "trip.mission.created",
	app.MissionPlanCommand:    "trip.mission.planned",
	app.MissionAssignCommand:  "trip.mission.assigned",
	app.MissionCancelCommand:  "trip.mission.cancelled",
	app.MissionVehicleCommand: "trip.mission.vehicle_changed",
	app.MissionReserveCommand: "trip.mission.reservation_requested",
}

// MissionAuditDefinitions registers one action per company command kind
// (B-BR-EMP-358, B-BR-EMP-385); responses are audited by their intake receipt.
func MissionAuditDefinitions() []audit.Definition {
	out := []audit.Definition{}
	for _, kind := range []app.MissionCommandKind{app.MissionCreate, app.MissionPlanCommand, app.MissionAssignCommand, app.MissionCancelCommand, app.MissionVehicleCommand, app.MissionReserveCommand} {
		out = append(out, audit.Definition{Action: missionActions[kind], TargetType: MissionTargetType})
	}
	return out
}

// MissionStore owns the mission commands and reads (company) and the
// response facts of the signed intake (EMP-TRIP-008, migration 000227).
// Availability is the EMP-FLEET-007 start decision used only as a warning;
// Reservations creates a mission's reservation (EMP-TRIP-023).
type MissionStore struct {
	Pool         *pgxpool.Pool
	Authority    app.MissionAuthority
	Audit        auditing.TransactionRunner
	Availability fleetapp.StartAvailabilityPort
	Reservations fleetapp.MissionReservationPort
}

var (
	_ app.MissionRepository    = (*MissionStore)(nil)
	_ app.MissionResponseStore = (*MissionStore)(nil)
)

func (s *MissionStore) ready(write bool) bool {
	return s != nil && s.Pool != nil && !absent(s.Authority) && (!write || !absent(s.Audit) && !absent(s.Availability))
}

// missionError keeps only registered refusals; provider details stay private.
func missionError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, audit.ErrReused) {
		return app.ErrOperationReused
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01") {
		return app.ErrUnavailable
	}
	for _, known := range []error{access.ErrNoMembership, access.ErrMembershipSuspended, access.ErrOrgSuspended, access.ErrOrgArchived, access.ErrSetupIncomplete, access.ErrFreshAuthRequired,
		access.ErrEntitlementRequired, access.ErrUnauthenticated, permission.ErrPermissionDenied, permission.ErrResourceNotFound, app.ErrOperationReused, app.ErrNotFound, app.ErrUnavailable,
		app.ErrMissionUnauthenticated, app.ErrMissionIneligible, app.ErrMissionAssetBusy, app.ErrMissionTripInProgress, trip.ErrConflict, trip.ErrInvalidTransition, trip.ErrUnsupportedCommand, trip.ErrInvalid, trip.ErrScope, trip.ErrForbidden,
		// EMP-TRIP-023: the reservation request keeps its window conflict
		// (only the window) and a window that has already started.
		fleetapp.ErrReservationConflict, fleet.ErrInvalid} {
		if errors.Is(err, known) {
			return err
		}
	}
	if code, ok := orgapi.Registered(err); ok {
		return code
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrNotFound
	}
	return app.ErrUnavailable
}

func validMissionCall(scope kernel.OrgScope, actor app.MissionActor, member string) error {
	if scope.Validate() != nil || !canonicalID(member) {
		return trip.ErrInvalid
	}
	return actor.Validate()
}

func at(v pgtype.Timestamptz) (time.Time, error) {
	if !v.Valid || v.InfinityModifier != pgtype.Finite {
		return time.Time{}, app.ErrUnavailable
	}
	return v.Time.UTC(), nil
}

// missionRow is the shared shape of every head query.
type missionRow struct {
	ID                   string
	UnitID               string
	AssetID              string
	Title                string
	StartsAt             pgtype.Timestamptz
	EndsAt               pgtype.Timestamptz
	State                string
	Revision             int64
	AssigneeEmployeeID   string
	AssigneeMembershipID string
	Answer               string
	AnswerReason         pgtype.Text
	CreatedAt            pgtype.Timestamptz
	UpdatedAt            pgtype.Timestamptz
}

func missionRecord(r missionRow) (app.MissionRecord, error) {
	v := app.MissionView{MissionID: r.ID, UnitID: r.UnitID, AssetID: r.AssetID, Title: r.Title, State: trip.MissionState(r.State), Revision: r.Revision,
		AssigneeEmployeeID: r.AssigneeEmployeeID, Answer: trip.MissionResponse(r.Answer), AnswerReason: optionalText(r.AnswerReason)}
	var err error
	if v.StartsAt, err = at(r.StartsAt); err != nil {
		return app.MissionRecord{}, err
	}
	if v.EndsAt, err = at(r.EndsAt); err != nil {
		return app.MissionRecord{}, err
	}
	if v.CreatedAt, err = at(r.CreatedAt); err != nil {
		return app.MissionRecord{}, err
	}
	if v.UpdatedAt, err = at(r.UpdatedAt); err != nil {
		return app.MissionRecord{}, err
	}
	return app.MissionRecord{View: v, AssigneeMembershipID: r.AssigneeMembershipID}, nil
}

func (s *MissionStore) head(ctx context.Context, queries *q.Queries, org, mission string, lock bool) (app.MissionRecord, error) {
	if lock {
		r, err := queries.MissionForUpdate(ctx, q.MissionForUpdateParams{OrgID: org, ID: mission})
		if err != nil {
			return app.MissionRecord{}, err
		}
		return missionRecord(missionRow(r))
	}
	r, err := queries.GetMission(ctx, q.GetMissionParams{OrgID: org, ID: mission})
	if err != nil {
		return app.MissionRecord{}, err
	}
	return missionRecord(missionRow(r))
}

func facts(r app.MissionRecord) app.MissionFacts {
	return app.MissionFacts{MissionID: r.View.MissionID, UnitID: r.View.UnitID, AssetID: r.View.AssetID}
}

// assignee resolves an employee of the organization (else not found) whose
// live membership is ACTIVE on an ACTIVE, unmerged record (else ineligible).
func assignee(ctx context.Context, queries *q.Queries, org, employee string) (string, error) {
	row, err := queries.MissionAssigneeFacts(ctx, q.MissionAssigneeFactsParams{OrgID: org, ID: employee})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", app.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if row.State != "ACTIVE" || row.Merged || !canonicalID(row.MembershipID) {
		return "", app.ErrMissionIneligible
	}
	return row.MembershipID, nil
}

// warning is the FLEET-007 start decision of the assignee at the planned
// start, reported only when the start would not be admitted.
func (s *MissionStore) warning(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, record app.MissionRecord, member string) (*app.MissionWarning, error) {
	if record.View.AssetID == "" {
		return nil, nil
	}
	decision, err := s.Availability.StartDecisionDBTX(ctx, syncapp.Borrow(tx), scope, record.View.AssetID, member, record.View.MissionID, record.View.StartsAt)
	if err != nil {
		return nil, app.ErrUnavailable
	}
	if decision.Admitted {
		return nil, nil
	}
	if decision.Code != "ASSET_BUSY" && decision.Code != "ASSET_UNAVAILABLE" || decision.Assessment.Availability == "" {
		return nil, app.ErrUnavailable
	}
	return &app.MissionWarning{Code: string(decision.Code), Availability: string(decision.Assessment.Availability)}, nil
}

func nullable(v string) pgtype.Text {
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

// create inserts the DRAFT head and its CREATE transition (B-BR-EMP-354).
func (s *MissionStore) create(ctx context.Context, queries *q.Queries, scope kernel.OrgScope, actor app.MissionActor, member, mission string, in app.MissionCommandInput) (app.MissionAck, error) {
	org := scope.OrgID().String()
	state, err := queries.MissionUnitState(ctx, q.MissionUnitStateParams{OrgID: org, ID: in.UnitID})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.MissionAck{}, app.ErrNotFound
	}
	if err != nil {
		return app.MissionAck{}, err
	}
	if state != "ACTIVE" {
		return app.MissionAck{}, app.ErrMissionIneligible
	}
	input := trip.MissionInput{Title: in.Title, Window: trip.MissionWindow{From: in.StartsAt, To: in.EndsAt}}
	if input.Reference, err = trip.NewMissionRef(scope, mission); err != nil {
		return app.MissionAck{}, app.ErrUnavailable
	}
	if input.Unit, err = trip.NewUnitRef(scope, in.UnitID); err != nil {
		return app.MissionAck{}, err
	}
	if in.AssetID != "" {
		asset, err := queries.MissionAssetFacts(ctx, q.MissionAssetFactsParams{OrgID: org, ID: in.AssetID})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.MissionAck{}, app.ErrNotFound
		}
		if err != nil {
			return app.MissionAck{}, err
		}
		if asset.State != "ACTIVE" || asset.Kind == "IMPLEMENT" {
			return app.MissionAck{}, app.ErrMissionIneligible
		}
		ref, err := trip.NewMissionAssetRef(scope, in.AssetID)
		if err != nil {
			return app.MissionAck{}, err
		}
		input.Asset = &ref
	}
	if _, err := trip.NewMission(scope, input); err != nil {
		return app.MissionAck{}, err
	}
	if err := queries.InsertMission(ctx, q.InsertMissionParams{OrgID: org, ID: mission, UnitID: in.UnitID, AssetID: nullable(in.AssetID), Title: in.Title,
		StartsAt: pgtype.Timestamptz{Time: in.StartsAt, Valid: true}, EndsAt: pgtype.Timestamptz{Time: in.EndsAt, Valid: true}, CreatedBy: actor.AccountID,
		CreatedByMembershipID: member, CreateOperationID: in.OperationID}); err != nil {
		return app.MissionAck{}, err
	}
	if err := queries.InsertMissionTransition(ctx, q.InsertMissionTransitionParams{OrgID: org, MissionID: mission, Revision: 1, Kind: string(app.MissionCreate),
		ToState: string(trip.MissionDraft), Source: "COMPANY", ActorAccountID: actor.AccountID, ActorMembershipID: member, OperationID: in.OperationID}); err != nil {
		return app.MissionAck{}, err
	}
	return app.MissionAck{MissionID: mission, Revision: 1, State: trip.MissionDraft}, nil
}

// planInput resolves the plan's unit and cost centre of the organization
// (else not found; archived is ineligible) and builds the domain input
// (EMP-TRIP-009, B-BR-EMP-382).
func planInput(ctx context.Context, queries *q.Queries, scope kernel.OrgScope, p app.MissionPlanFields) (trip.PlanInput, error) {
	org := scope.OrgID().String()
	for _, ref := range []struct {
		id   string
		read func() (string, error)
	}{
		{p.DestinationUnitID, func() (string, error) {
			return queries.MissionUnitState(ctx, q.MissionUnitStateParams{OrgID: org, ID: p.DestinationUnitID})
		}},
		{p.CostCentreID, func() (string, error) {
			return queries.MissionCostCentreState(ctx, q.MissionCostCentreStateParams{OrgID: org, ID: p.CostCentreID})
		}},
	} {
		if ref.id == "" {
			continue
		}
		state, err := ref.read()
		if errors.Is(err, pgx.ErrNoRows) {
			return trip.PlanInput{}, app.ErrNotFound
		}
		if err != nil {
			return trip.PlanInput{}, err
		}
		if state != "ACTIVE" {
			return trip.PlanInput{}, app.ErrMissionIneligible
		}
	}
	return p.Domain(scope)
}

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

// planRow is the planning revision of a decided PLAN.
func planRow(org string, actor app.MissionActor, member string, in app.MissionCommandInput, revision int64, plan trip.Plan) q.InsertMissionPlanParams {
	v := plan.Snapshot()
	row := q.InsertMissionPlanParams{OrgID: org, MissionID: in.MissionID, Revision: revision, OperationID: in.OperationID, DestinationText: text(v.DestinationText), Reason: v.Reason,
		LoadKind: string(v.Load), CargoDescription: text(v.CargoDescription), PassengerCount: int4(v.Passengers), PlannedBy: actor.AccountID, PlannedByMembershipID: member}
	if v.DestinationUnit != nil {
		row.DestinationUnitID = nullable(v.DestinationUnit.ID())
	}
	if v.CostCentre != nil {
		row.CostCentreID = nullable(v.CostCentre.ID())
	}
	return row
}

// vehicle decides a vehicle change (EMP-TRIP-013, B-BR-EMP-387/388), first
// failure first: the new vehicle of the organization (else not found), the
// planner's coverage of the mission with it, its lifecycle and kind, the pure
// rules, a current assignee's coverage, a trip the assignee runs on the
// current vehicle, then the new vehicle's FLEET-007 assessment at the planned
// start. The assessment does not depend on the starter, so a mission without
// an assignee reads it with the planner's membership.
func (s *MissionStore) vehicle(ctx context.Context, tx pgx.Tx, queries *q.Queries, scope kernel.OrgScope, actor app.MissionActor, member string, in app.MissionCommandInput,
	record app.MissionRecord, current trip.Mission) (trip.Mission, q.InsertMissionVehicleParams, error) {
	org := scope.OrgID().String()
	asset, err := queries.MissionAssetFacts(ctx, q.MissionAssetFactsParams{OrgID: org, ID: in.AssetID})
	if errors.Is(err, pgx.ErrNoRows) {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrNotFound
	}
	if err != nil {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, err
	}
	after := facts(record)
	after.AssetID = in.AssetID
	if err := s.Authority.CoversMissionTx(ctx, tx, scope, member, after); err != nil {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, err
	}
	if asset.State != "ACTIVE" || asset.Kind == "IMPLEMENT" {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrMissionIneligible
	}
	ref, err := trip.NewMissionAssetRef(scope, in.AssetID)
	if err != nil {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, err
	}
	next, err := current.ChangeVehicle(scope, in.ExpectedRevision, ref, in.Reason)
	if err != nil {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, err
	}
	if state := record.View.State; record.AssigneeMembershipID != "" && (state == trip.MissionAssigned || state == trip.MissionAccepted) {
		eligible, err := s.Authority.EligibleAssigneeTx(ctx, tx, scope, record.AssigneeMembershipID, after)
		if err != nil {
			return trip.Mission{}, q.InsertMissionVehicleParams{}, err
		}
		if !eligible {
			return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrMissionIneligible
		}
	}
	if record.View.AssetID != "" && record.View.AssigneeEmployeeID != "" {
		running, err := queries.MissionAssigneeTripRunning(ctx, q.MissionAssigneeTripRunningParams{OrgID: org, AssetID: record.View.AssetID, EmployeeID: record.View.AssigneeEmployeeID})
		if err != nil {
			return trip.Mission{}, q.InsertMissionVehicleParams{}, err
		}
		if running {
			return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrMissionTripInProgress
		}
	}
	starter := record.AssigneeMembershipID
	if starter == "" {
		starter = member
	}
	decision, err := s.Availability.StartDecisionDBTX(ctx, syncapp.Borrow(tx), scope, in.AssetID, starter, record.View.MissionID, record.View.StartsAt)
	if err != nil {
		return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrUnavailable
	}
	switch decision.Assessment.Availability {
	case fleet.InUse:
		return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrMissionAssetBusy
	case fleet.Unavailable, fleet.InMaintenance, fleet.Blocked:
		return trip.Mission{}, q.InsertMissionVehicleParams{}, app.ErrMissionIneligible
	}
	return next, q.InsertMissionVehicleParams{OrgID: org, MissionID: in.MissionID, Revision: record.View.Revision + 1, OperationID: in.OperationID, PreviousAssetID: nullable(record.View.AssetID),
		AssetID: in.AssetID, Reason: in.Reason, ChangedBy: actor.AccountID, ChangedByMembershipID: member}, nil
}

// change applies PLAN, ASSIGN, CANCEL, VEHICLE or RESERVE to the locked head
// through the pure rules; reservation is the new reservation of a RESERVE.
func (s *MissionStore) change(ctx context.Context, tx pgx.Tx, queries *q.Queries, scope kernel.OrgScope, actor app.MissionActor, member, reservation, digest string, in app.MissionCommandInput) (app.MissionAck, error) {
	org := scope.OrgID().String()
	record, err := s.head(ctx, queries, org, in.MissionID, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.MissionAck{}, app.ErrNotFound
	}
	if err != nil {
		return app.MissionAck{}, err
	}
	current, err := record.Domain(scope)
	if err != nil {
		return app.MissionAck{}, err
	}
	transition := q.InsertMissionTransitionParams{OrgID: org, MissionID: in.MissionID, Revision: record.View.Revision + 1, Kind: string(in.Kind),
		FromState: nullable(string(record.View.State)), Source: "COMPANY", ActorAccountID: actor.AccountID, ActorMembershipID: member, OperationID: in.OperationID}
	var next trip.Mission
	var warning *app.MissionWarning
	var planned *q.InsertMissionPlanParams
	var changed *q.InsertMissionVehicleParams
	var reserved *fleetapp.MissionReservation
	switch in.Kind {
	case app.MissionReserveCommand:
		// EMP-TRIP-023 (B-BR-EMP-414): the mission's vehicle for its planned
		// window; the reservation follows the RESERVE revision.
		if absent(s.Reservations) || !canonicalID(reservation) {
			return app.MissionAck{}, app.ErrUnavailable
		}
		if next, err = current.Reserve(scope, in.ExpectedRevision); err != nil {
			return app.MissionAck{}, err
		}
		window, err := fleet.NewReservationWindow(record.View.StartsAt, record.View.EndsAt)
		if err != nil {
			return app.MissionAck{}, app.ErrUnavailable
		}
		reserved = &fleetapp.MissionReservation{ID: reservation, OperationID: in.OperationID, ActorAccountID: actor.AccountID, AssetID: record.View.AssetID,
			MissionID: in.MissionID, Purpose: in.Reason, Window: window}
	case app.MissionVehicleCommand:
		var row q.InsertMissionVehicleParams
		if next, row, err = s.vehicle(ctx, tx, queries, scope, actor, member, in, record, current); err != nil {
			return app.MissionAck{}, err
		}
		changed = &row
	case app.MissionPlanCommand:
		input, err := planInput(ctx, queries, scope, *in.Plan)
		if err != nil {
			return app.MissionAck{}, err
		}
		var plan trip.Plan
		if next, plan, err = current.Plan(scope, in.ExpectedRevision, input); err != nil {
			return app.MissionAck{}, err
		}
		row := planRow(org, actor, member, in, record.View.Revision+1, plan)
		planned = &row
	case app.MissionAssignCommand:
		target, err := assignee(ctx, queries, org, in.AssigneeEmployeeID)
		if err != nil {
			return app.MissionAck{}, err
		}
		var to trip.MissionAssignee
		if to.Employee, err = trip.NewEmployeeRef(scope, in.AssigneeEmployeeID); err != nil {
			return app.MissionAck{}, err
		}
		if to.Member, err = trip.NewMembershipRef(scope, target); err != nil {
			return app.MissionAck{}, app.ErrUnavailable
		}
		if next, err = current.Assign(scope, in.ExpectedRevision, to); err != nil {
			return app.MissionAck{}, err
		}
		eligible, err := s.Authority.EligibleAssigneeTx(ctx, tx, scope, target, facts(record))
		if err != nil {
			return app.MissionAck{}, err
		}
		if !eligible {
			return app.MissionAck{}, app.ErrMissionIneligible
		}
		if warning, err = s.warning(ctx, tx, scope, record, target); err != nil {
			return app.MissionAck{}, err
		}
	case app.MissionCancelCommand:
		if next, err = current.Cancel(scope, in.ExpectedRevision, in.Reason); err != nil {
			return app.MissionAck{}, err
		}
		transition.Reason = nullable(in.Reason)
	default:
		return app.MissionAck{}, trip.ErrInvalid
	}
	v := next.Snapshot()
	employee, membership := "", ""
	if v.Assignee != nil {
		employee, membership = v.Assignee.Employee.ID(), v.Assignee.Member.ID()
	}
	transition.ToState, transition.AssigneeEmployeeID, transition.AssigneeMembershipID = string(v.State), nullable(employee), nullable(membership)
	if err := queries.InsertMissionTransition(ctx, transition); err != nil {
		return app.MissionAck{}, err
	}
	if reserved != nil {
		reserved.Digest = digest
		if err := s.Reservations.RequestMissionReservationTx(ctx, tx, scope, *reserved); err != nil {
			return app.MissionAck{}, err
		}
	}
	if planned != nil {
		if err := queries.InsertMissionPlan(ctx, *planned); err != nil {
			return app.MissionAck{}, err
		}
	}
	if changed != nil {
		if err := queries.InsertMissionVehicle(ctx, *changed); err != nil {
			return app.MissionAck{}, err
		}
		// Only the vehicle and the revision move (EDR-251).
		if n, err := queries.ChangeMissionVehicle(ctx, q.ChangeMissionVehicleParams{OrgID: org, ID: in.MissionID, Revision: record.View.Revision, AssetID: changed.AssetID}); err != nil || n != 1 {
			if err == nil {
				err = trip.ErrConflict
			}
			return app.MissionAck{}, err
		}
		return app.MissionAck{MissionID: in.MissionID, Revision: v.Revision, State: v.State, AssigneeEmployeeID: employee}, nil
	}
	advance := q.AdvanceMissionParams{OrgID: org, ID: in.MissionID, Revision: record.View.Revision, State: string(v.State), AssigneeEmployeeID: nullable(employee), AssigneeMembershipID: nullable(membership)}
	if v.Answer != nil {
		advance.Answer, advance.AnswerReason = nullable(string(v.Answer.Kind)), text(v.Answer.Reason)
	}
	if n, err := queries.AdvanceMission(ctx, advance); err != nil || n != 1 {
		if err == nil {
			err = trip.ErrConflict
		}
		return app.MissionAck{}, err
	}
	if planned != nil {
		if err := insertPlanStops(ctx, tx, org, in.MissionID, planned.Revision, in.Plan.Stops); err != nil {
			return app.MissionAck{}, err
		}
	}
	ack := app.MissionAck{MissionID: in.MissionID, Revision: v.Revision, State: v.State, AssigneeEmployeeID: employee, Warning: warning}
	if reserved != nil {
		ack.ReservationID = reserved.ID
	}
	return ack, nil
}

// CommandMission runs one command under the organization root lock:
// authority, receipt replay, exactly one audit event, the effect, the receipt
// and authority again, in one transaction (B-BR-EMP-358).
func (s *MissionStore) CommandMission(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member, newID string, command app.MissionCommand) (app.MissionAck, bool, error) {
	if err := validMissionCall(scope, actor, member); err != nil {
		return app.MissionAck{}, false, err
	}
	in, err := command.Snapshot()
	if err != nil {
		return app.MissionAck{}, false, err
	}
	mission, target := in.MissionID, in.MissionID
	if in.Kind == app.MissionCreate {
		mission, target = newID, scope.OrgID().String()
	}
	reservation := ""
	if in.Kind == app.MissionReserveCommand {
		reservation = newID
	}
	if !canonicalID(mission) || in.Kind != app.MissionCreate && in.Kind != app.MissionReserveCommand && newID != "" || in.Kind == app.MissionReserveCommand && !canonicalID(newID) {
		return app.MissionAck{}, false, trip.ErrInvalid
	}
	if !s.ready(true) {
		return app.MissionAck{}, false, app.ErrUnavailable
	}
	org, digest := scope.OrgID().String(), command.Digest(scope)
	var ack app.MissionAck
	replayed := false
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckMissionTx(ctx, tx, scope, actor, member, target, app.MissionManage); err != nil {
			return err
		}
		queries := q.New(tx)
		state, err := queries.MissionRootLock(ctx, org)
		if err != nil {
			return err
		}
		if !state.Valid || state.String != "ACTIVE" {
			return access.ErrSetupIncomplete
		}
		prior, err := queries.MissionCommandReceipt(ctx, q.MissionCommandReceiptParams{OrgID: org, OperationID: in.OperationID})
		if err == nil {
			if prior.ActorID != actor.AccountID || prior.Kind != string(in.Kind) || prior.RequestHash != digest || in.Kind != app.MissionCreate && prior.MissionID != in.MissionID {
				return app.ErrOperationReused
			}
			ack = app.MissionAck{MissionID: prior.MissionID, Revision: prior.ResultRevision, State: trip.MissionState(prior.ResultState), AssigneeEmployeeID: prior.AssigneeEmployeeID}
			if prior.WarningCode != "" {
				ack.Warning = &app.MissionWarning{Code: prior.WarningCode, Availability: prior.WarningAvailability}
			}
			if in.Kind == app.MissionReserveCommand {
				if absent(s.Reservations) {
					return app.ErrUnavailable
				}
				if ack.ReservationID, err = s.Reservations.MissionReservationOfTx(ctx, tx, scope, in.OperationID); err != nil {
					return err
				}
			}
			replayed = true
			return s.Authority.CheckMissionTx(ctx, tx, scope, actor, member, target, app.MissionManage)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		event := audit.Event{OperationID: in.OperationID, ActorID: actor.AccountID, Action: missionActions[in.Kind], TargetType: MissionTargetType, TargetID: mission, RequestHash: digest}
		repeated, err := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			queries := q.New(tx)
			var err error
			if in.Kind == app.MissionCreate {
				ack, err = s.create(ctx, queries, scope, actor, member, mission, in)
			} else {
				ack, err = s.change(ctx, tx, queries, scope, actor, member, reservation, digest, in)
			}
			if err != nil {
				return err
			}
			receipt := q.InsertMissionCommandParams{OrgID: org, OperationID: in.OperationID, ActorID: actor.AccountID, MissionID: mission, Kind: string(in.Kind), RequestHash: digest,
				ResultRevision: ack.Revision, ResultState: string(ack.State)}
			if ack.Warning != nil {
				receipt.WarningCode, receipt.WarningAvailability = nullable(ack.Warning.Code), nullable(ack.Warning.Availability)
			}
			return queries.InsertMissionCommand(ctx, receipt)
		})
		if err != nil {
			return err
		}
		if repeated {
			return app.ErrUnavailable
		}
		return s.Authority.CheckMissionTx(ctx, tx, scope, actor, member, target, app.MissionManage)
	})
	if err != nil {
		return app.MissionAck{}, false, missionError(ctx, err)
	}
	return ack, replayed, nil
}

// insertPlanStops stores the planned stops of the planning revision a PLAN
// produced (EMP-TRIP-010, B-BR-EMP-475), after the head moved and before the
// receipt; the database re-proves the transaction, the head and the order
// (migration 000256). The mission sqlc stanza does not include the stop
// table, so these are raw parametrized statements (EDR-310).
func insertPlanStops(ctx context.Context, tx pgx.Tx, org, mission string, revision int64, places []string) error {
	stops, err := trip.NewPlannedStops(places)
	if err != nil {
		return err
	}
	for i, place := range stops.Places() {
		if _, err := tx.Exec(ctx, `INSERT INTO org_trip_mission_plan_stops(org_id,mission_id,revision,sequence,place_text) VALUES($1::uuid,$2::uuid,$3,$4,$5)`,
			org, mission, revision, i+1, place); err != nil {
			return err
		}
	}
	return nil
}

// planStops reads the planned stops of the given planning revisions, keyed
// by mission; a revision without stops is absent.
func planStops(ctx context.Context, db q.DBTX, org string, revisions map[string]int64) (map[string][]string, error) {
	out := map[string][]string{}
	if len(revisions) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(revisions))
	for id := range revisions {
		ids = append(ids, id)
	}
	rows, err := db.Query(ctx, `SELECT mission_id::text,revision,sequence,place_text FROM org_trip_mission_plan_stops
WHERE org_id=$1::uuid AND mission_id=ANY($2::uuid[]) ORDER BY mission_id,revision,sequence`, org, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mission, place string
		var revision int64
		var sequence int16
		if err := rows.Scan(&mission, &revision, &sequence, &place); err != nil {
			return nil, err
		}
		if revisions[mission] != revision {
			continue
		}
		if int(sequence) != len(out[mission])+1 {
			return nil, app.ErrUnavailable
		}
		out[mission] = append(out[mission], place)
	}
	return out, rows.Err()
}

// withPlans attaches each mission's current planning revision (EMP-TRIP-009)
// with its planned stops (EMP-TRIP-010).
func withPlans(ctx context.Context, db q.DBTX, queries *q.Queries, org string, views []app.MissionView) error {
	if len(views) == 0 {
		return nil
	}
	ids := make([]string, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.MissionID)
	}
	rows, err := queries.MissionPlans(ctx, q.MissionPlansParams{OrgID: org, MissionIds: ids})
	if err != nil {
		return err
	}
	plans := make(map[string]*app.MissionPlanView, len(rows))
	for _, r := range rows {
		planned, err := at(r.RecordedAt)
		if err != nil {
			return err
		}
		fields := app.MissionPlanFields{DestinationText: optionalText(r.DestinationText), DestinationUnitID: r.DestinationUnitID, Reason: r.Reason, CostCentreID: r.CostCentreID,
			Load: r.LoadKind, CargoDescription: optionalText(r.CargoDescription)}
		if r.PassengerCount.Valid {
			n := int(r.PassengerCount.Int32)
			fields.Passengers = &n
		}
		if _, seen := plans[r.MissionID]; seen {
			return app.ErrUnavailable
		}
		plans[r.MissionID] = &app.MissionPlanView{Revision: r.Revision, Fields: fields, PlannedAt: planned}
	}
	revisions := make(map[string]int64, len(plans))
	for mission, plan := range plans {
		revisions[mission] = plan.Revision
	}
	stops, err := planStops(ctx, db, org, revisions)
	if err != nil {
		return err
	}
	for mission, places := range stops {
		plans[mission].Fields.Stops = places
	}
	for i := range views {
		views[i].Plan = plans[views[i].MissionID]
	}
	return nil
}

// readTx runs one read between two authority checks of the action and
// target, with the transaction itself for reads that consult the authority
// per row (EDR-304) or read the stop table (EDR-310).
func (s *MissionStore) readTx(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member, target string, action app.MissionAction, call func(pgx.Tx, *q.Queries) error) error {
	if err := validMissionCall(scope, actor, member); err != nil {
		return err
	}
	if !s.ready(false) {
		return app.ErrUnavailable
	}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckMissionTx(ctx, tx, scope, actor, member, target, action); err != nil {
			return err
		}
		if err := call(tx, q.New(tx)); err != nil {
			return err
		}
		return s.Authority.CheckMissionTx(ctx, tx, scope, actor, member, target, action)
	})
	return missionError(ctx, err)
}

// reachTx runs the mission list between two proofs of the member's reach.
func (s *MissionStore) reachTx(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member string, list func(pgx.Tx, *q.Queries, permission.Reach) error) error {
	if err := validMissionCall(scope, actor, member); err != nil {
		return err
	}
	if !s.ready(false) {
		return app.ErrUnavailable
	}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		return access.WithinReach(func() (permission.Reach, error) { return s.Authority.MissionReachTx(ctx, tx, scope, actor, member) },
			func(reach permission.Reach) error { return list(tx, q.New(tx), reach) })
	})
	return missionError(ctx, err)
}

// ListMissions pages the missions the member reaches (B-BR-EMP-700), or the
// member's own.
func (s *MissionStore) ListMissions(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member string, own bool, filter app.MissionFilter) (app.MissionPage, error) {
	if err := filter.Validate(); err != nil {
		return app.MissionPage{}, err
	}
	var page app.MissionPage
	list := func(tx pgx.Tx, queries *q.Queries, reach permission.Reach) error {
		org := scope.OrgID().String()
		var rows []missionRow
		if own {
			found, err := queries.ListOwnMissions(ctx, q.ListOwnMissionsParams{OrgID: org, MembershipID: member, AfterID: filter.AfterID, PageLimit: int32(filter.Limit) + 1})
			if err != nil {
				return err
			}
			for _, r := range found {
				rows = append(rows, missionRow(r))
			}
		} else {
			found, err := queries.ListMissions(ctx, q.ListMissionsParams{OrgID: org, AfterID: filter.AfterID, ReachAll: reach.All, ReachUnits: reach.Units, ReachAssets: reach.Assets, PageLimit: int32(filter.Limit) + 1})
			if err != nil {
				return err
			}
			for _, r := range found {
				rows = append(rows, missionRow(r))
			}
		}
		page = app.MissionPage{Missions: make([]app.MissionView, 0, min(len(rows), filter.Limit))}
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Missions[len(page.Missions)-1].MissionID
				break
			}
			record, err := missionRecord(r)
			if err != nil || own && record.AssigneeMembershipID != member {
				return app.ErrUnavailable
			}
			page.Missions = append(page.Missions, record.View)
		}
		return withPlans(ctx, tx, queries, org, page.Missions)
	}
	var err error
	if own {
		// The member's own missions: the assignee filter is the scope.
		err = s.readTx(ctx, scope, actor, member, member, app.MissionOwnRead, func(tx pgx.Tx, queries *q.Queries) error {
			return list(tx, queries, permission.Reach{})
		})
	} else {
		err = s.reachTx(ctx, scope, actor, member, list)
	}
	if err != nil {
		return app.MissionPage{}, err
	}
	return page, nil
}

// ReadMission reads one mission of the scope.
func (s *MissionStore) ReadMission(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member, mission string) (app.MissionView, error) {
	var v app.MissionView
	err := s.readTx(ctx, scope, actor, member, mission, app.MissionRead, func(tx pgx.Tx, queries *q.Queries) error {
		record, err := s.head(ctx, queries, scope.OrgID().String(), mission, false)
		if err != nil {
			return err
		}
		views := []app.MissionView{record.View}
		if err := withPlans(ctx, tx, queries, scope.OrgID().String(), views); err != nil {
			return err
		}
		v = views[0]
		return nil
	})
	if err != nil {
		return app.MissionView{}, err
	}
	return v, nil
}

// ListMissionAssignees pages the employees eligible for one mission
// (EMP-TRIP-022, EDR-304): it scans at most filter.Limit candidates (ACTIVE,
// unmerged, with an ACTIVE account-linked membership) in employee order
// between two authority checks of the mission read and keeps those the
// assignment command would accept (EligibleAssigneeTx); NextID is the last
// scanned employee when more remain.
type missionReadiness interface {
	AssessMissionTx(context.Context, pgx.Tx, kernel.OrgScope, app.MissionActor, string, app.MissionView, *app.MissionAssigneePage) error
}

func (s *MissionStore) ListMissionAssignees(ctx context.Context, scope kernel.OrgScope, actor app.MissionActor, member, mission string, filter app.MissionAssigneeFilter) (app.MissionAssigneePage, error) {
	if err := filter.Validate(); err != nil {
		return app.MissionAssigneePage{}, err
	}
	if !canonicalID(mission) {
		return app.MissionAssigneePage{}, app.ErrNotFound
	}
	page := app.MissionAssigneePage{Assignees: []app.MissionAssignee{}}
	err := s.readTx(ctx, scope, actor, member, mission, app.MissionRead, func(tx pgx.Tx, queries *q.Queries) error {
		org := scope.OrgID().String()
		record, err := s.head(ctx, queries, org, mission, false)
		if err != nil {
			return err
		}
		rows, err := queries.ListMissionAssigneeCandidates(ctx, q.ListMissionAssigneeCandidatesParams{OrgID: org, AfterID: filter.AfterID, PageLimit: int32(filter.Limit) + 1})
		if err != nil {
			return err
		}
		more := len(rows) > filter.Limit
		if more {
			rows = rows[:filter.Limit]
		}
		prior := filter.AfterID
		for _, row := range rows {
			// One live membership per employee; a repeated or unordered row
			// is not a usable source.
			if !canonicalID(row.EmployeeID) || !canonicalID(row.MembershipID) || row.EmployeeID <= prior {
				return app.ErrUnavailable
			}
			prior = row.EmployeeID
			eligible, err := s.Authority.EligibleAssigneeTx(ctx, tx, scope, row.MembershipID, facts(record))
			if err != nil {
				return err
			}
			if eligible {
				page.Assignees = append(page.Assignees, app.MissionAssignee{EmployeeID: row.EmployeeID, DisplayName: row.DisplayName, RegistrationNumber: row.RegistrationNumber})
			}
		}
		if more {
			page.NextID = prior
		}
		if filter.Qualifications {
			authority, ok := s.Authority.(missionReadiness)
			if !ok {
				return app.ErrUnavailable
			}
			views := []app.MissionView{record.View}
			if err := withPlans(ctx, tx, queries, org, views); err != nil {
				return err
			}
			return authority.AssessMissionTx(ctx, tx, scope, actor, member, views[0], &page)
		}
		return nil
	})
	if err != nil {
		return app.MissionAssigneePage{}, err
	}
	return page, nil
}

// ---- response facts on the borrowed intake transaction (EDR-229) ----

func (s *MissionStore) port(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope) (*q.Queries, error) {
	db = syncapp.Borrow(db)
	if s == nil || db == nil || database.ValidateOrgDBTX(ctx, db, scope) != nil {
		return nil, app.ErrUnavailable
	}
	return q.New(db), nil
}

// MissionTx reads the stored head; with lock it takes the organization root
// and then the mission row, the lock order of the company commands.
func (s *MissionStore) MissionTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, mission string, lock bool) (app.MissionRecord, error) {
	queries, err := s.port(ctx, db, scope)
	if err != nil || !canonicalID(mission) {
		return app.MissionRecord{}, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	if lock {
		// Root before the mission row: the order of every company command.
		if _, err := queries.MissionRootLock(ctx, org); err != nil {
			return app.MissionRecord{}, storeError(err)
		}
	}
	record, err := s.head(ctx, queries, org, mission, lock)
	if err != nil {
		return app.MissionRecord{}, storeError(err)
	}
	return record, nil
}

// RecordResponseTx appends the response transition of the source and moves
// the head to the decided mission.
func (s *MissionStore) RecordResponseTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, command app.RespondCommand, record app.MissionRecord, next trip.Mission) error {
	queries, err := s.port(ctx, db, scope)
	if err != nil {
		return err
	}
	v, err := command.Snapshot()
	n := next.Snapshot()
	if err != nil || source.MembershipID != v.AuthorMembershipID || n.Answer == nil || n.Assignee == nil || n.Answer.Member.ID() != source.MembershipID ||
		n.Assignee.Member.ID() != record.AssigneeMembershipID || n.Revision != record.View.Revision+1 || n.Reference.ID() != record.View.MissionID {
		return app.ErrUnavailable
	}
	org := scope.OrgID().String()
	if err := queries.InsertMissionTransition(ctx, q.InsertMissionTransitionParams{OrgID: org, MissionID: v.MissionID, Revision: n.Revision, Kind: string(n.Answer.Kind.Command()),
		FromState: nullable(string(record.View.State)), ToState: string(n.State), Source: "DEVICE", ActorAccountID: source.Actor.AccountID, ActorMembershipID: source.MembershipID,
		OperationID: v.OperationID, EnrollmentID: nullable(source.EnrollmentID), AssigneeEmployeeID: nullable(record.View.AssigneeEmployeeID),
		AssigneeMembershipID: nullable(record.AssigneeMembershipID), Reason: text(v.Reason)}); err != nil {
		return storeError(err)
	}
	changed, err := queries.AdvanceMission(ctx, q.AdvanceMissionParams{OrgID: org, ID: v.MissionID, Revision: record.View.Revision, State: string(n.State),
		AssigneeEmployeeID: nullable(record.View.AssigneeEmployeeID), AssigneeMembershipID: nullable(record.AssigneeMembershipID), Answer: nullable(string(n.Answer.Kind)), AnswerReason: text(n.Answer.Reason)})
	if err != nil || changed != 1 {
		return app.ErrUnavailable
	}
	return nil
}

// ResponseTx reads the stored response of one operation.
func (s *MissionStore) ResponseTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, operation string) (app.MissionResponseRecord, error) {
	queries, err := s.port(ctx, db, scope)
	if err != nil || !canonicalID(operation) {
		return app.MissionResponseRecord{}, app.ErrUnavailable
	}
	row, err := queries.MissionResponse(ctx, q.MissionResponseParams{OrgID: scope.OrgID().String(), OperationID: operation})
	if err != nil {
		return app.MissionResponseRecord{}, storeError(err)
	}
	kind := trip.ResponseAccept
	switch trip.MissionCommand(row.Kind) {
	case trip.MissionAccept:
	case trip.MissionDecline:
		kind = trip.ResponseDecline
	default:
		return app.MissionResponseRecord{}, app.ErrUnavailable
	}
	return app.MissionResponseRecord{MissionID: row.MissionID, OperationID: row.OperationID, ActorMembershipID: row.ActorMembershipID, ActorAccountID: row.ActorAccountID,
		EnrollmentID: row.EnrollmentID, Revision: row.Revision, Response: kind, Reason: optionalText(row.Reason)}, nil
}
