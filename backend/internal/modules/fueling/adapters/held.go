package adapters

import (
	"context"
	"errors"

	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	heldcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// WithHeldCosts gives the fueling owner its held path (B-BR-EMP-637): work of
// an ended access, a suspension, an earlier plan, a changed right, a disposed
// asset or an asset in the workshop waits for one company decision.
func WithHeldCosts(handler syncapp.Handler, keeper heldcost.Keeper, workshop fleetapp.MaintenanceHoldPort) (syncapp.Handler, error) {
	if absent(keeper) || absent(workshop) {
		return nil, syncapp.ErrUnavailable
	}
	switch h := handler.(type) {
	case *intakeHandler:
		held := *h
		held.holds, held.workshop = keeper, workshop
		return &held, nil
	case *planAwareIntake:
		held, intake := *h, *h.intakeHandler
		intake.holds, intake.workshop = keeper, workshop
		held.intakeHandler = &intake
		return &held, nil
	}
	return nil, syncapp.ErrUnavailable
}

func (h *intakeHandler) hold(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, asset, code string) (syncapp.Outcome, error) {
	if h.holds == nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	outcome, err := h.holds.HoldTx(ctx, syncapp.Borrow(db), source, op, asset, code)
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	return outcome, nil
}

// HoldLate validates the payload and its target without current authority,
// except for an earlier plan, whose member is still current.
func (h *intakeHandler) HoldLate(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, code string) (syncapp.Outcome, error) {
	if h == nil || h.holds == nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	command, err := h.request(ctx, db, source, op, syncapp.Write)
	if errors.Is(err, app.ErrMalformed) {
		return malformed(), nil
	}
	if err != nil {
		return syncapp.Outcome{}, err
	}
	v, err := command.Snapshot()
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	borrowed, scope := syncapp.Borrow(db), source.Scope
	if code == syncapp.StatePlanCode {
		authority, ok := h.authority.(planHoldAuthority)
		if !ok {
			return syncapp.Outcome{}, syncapp.ErrUnavailable
		}
		employee, err := h.store.AuthorEmployeeTx(ctx, borrowed, scope, source.MembershipID)
		if err != nil {
			return syncapp.Outcome{}, denied(err)
		}
		if _, err := authority.ClassifyFuelingForPlanHoldTx(ctx, borrowed, scope, source, v.AssetID, employee == v.ResponsibleID, v.Declared.OccurredAt); err != nil {
			return syncapp.Outcome{}, denied(err)
		}
	}
	// The same root and asset locks as the ordinary intake.
	if _, err := h.readings.MeterAssetDisposalTx(ctx, borrowed, scope, v.AssetID); errors.Is(err, fleetapp.ErrNotFound) {
		return malformed(), nil
	} else if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	facts, err := h.store.PrepareFuelingTx(ctx, borrowed, scope, source, command)
	if errors.Is(err, app.ErrNotFound) {
		return malformed(), nil
	}
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	fits, err := fittingReading(ctx, borrowed, scope, h.readings, v)
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if facts.AssetState == "DRAFT" || facts.ExistingOperation != "" || !facts.ResponsibleKnown || !fits {
		return malformed(), nil
	}
	return h.hold(ctx, db, source, op, v.AssetID, code)
}

// fittingReading reports whether the declared reading names a current meter
// segment of the asset that admits its instant and value.
func fittingReading(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, readings fleetapp.MeterIntakeLookup, v app.CommandInput) (bool, error) {
	if v.Reading == nil {
		return true, nil
	}
	view, err := readings.ReadMeterTargetTx(ctx, db, scope, v.AssetID, v.Reading.MeterID, v.Reading.SegmentID)
	if errors.Is(err, fleetapp.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return view.Reference.Asset().Validate(scope) == nil && view.Reference.Asset().ID().Value() == v.AssetID && view.Reference.ID() == v.Reading.MeterID &&
		view.Segment.ID() == v.Reading.SegmentID && view.Segment.Meter() == view.Reference && app.ReadingFits(v, &view), nil
}

// HeldFuelings stores the original fueling of an accepted held operation.
type HeldFuelings struct {
	Store    app.Store
	Readings app.Readings
	Reviewed fleetapp.ReviewedReadingRepository
	Costs    app.CostProjection
}

var _ heldcost.Owner = HeldFuelings{}

func (o HeldFuelings) prepare(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation) (app.Command, app.Prepared, string, error) {
	if absent(o.Store) || absent(o.Readings) || absent(o.Reviewed) || absent(o.Costs) || db == nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	command, err := app.ParseOperationWithTrip(op)
	if err != nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	v, err := command.Snapshot()
	if err != nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	facts, err := o.Store.PrepareFuelingTx(ctx, db, scope, source, command)
	if err != nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	fits, err := fittingReading(ctx, db, scope, o.Readings, v)
	if err != nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	switch {
	case facts.ExistingOperation != "":
		return command, facts, heldcost.BlockedIdentity, nil
	case facts.AssetState == "DRAFT":
		return command, facts, heldcost.BlockedAsset, nil
	case !fits:
		return command, facts, heldcost.BlockedReading, nil
	}
	return command, facts, "", nil
}

// BlockedTx names why the fueling can no longer be stored.
func (o HeldFuelings) BlockedTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation) (string, error) {
	if kind := op.Snapshot().Type; kind == app.CorrectOperation || kind == app.CancelOperation {
		return heldcost.BlockedChange, nil
	}
	_, _, blocked, err := o.prepare(ctx, db, scope, source, op)
	return blocked, err
}

// AcceptHeldTx stores the reviewed reading, the fueling and its one expense at
// the original receipt. The record stays SUBMITTED for the normal review.
func (o HeldFuelings) AcceptHeldTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation, acceptance heldcost.Acceptance) error {
	if absent(o.Readings) {
		return heldcost.ErrUnavailable
	}
	asset := ""
	if command, err := app.ParseOperationWithTrip(op); err == nil {
		if v, err := command.Snapshot(); err == nil {
			asset = v.AssetID
		}
	}
	if _, err := o.Readings.MeterAssetDisposalTx(ctx, db, scope, asset); err != nil {
		return heldcost.ErrUnavailable
	}
	command, facts, blocked, err := o.prepare(ctx, db, scope, source, op)
	if err != nil {
		return err
	}
	if blocked != "" {
		return heldcost.ErrUnacceptable
	}
	v, err := command.Snapshot()
	if err != nil {
		return heldcost.ErrUnavailable
	}
	reading, ok, err := command.MeterCommand()
	if err != nil {
		return heldcost.ErrUnavailable
	}
	if ok {
		stored, err := o.Reviewed.ApplyReviewedEmbeddedTx(ctx, db, scope, fleetapp.ReviewedEmbeddedReading{ResolutionID: acceptance.ResolutionID, AuthorMembershipID: source.MembershipID,
			EnrollmentID: source.EnrollmentID, ReceivedAt: acceptance.ReceivedAt, Command: reading})
		if err != nil {
			return err
		}
		if got := stored.Snapshot(); got.Reference.ID() != v.Reading.ReadingID || got.Origin != meter.Fueling || got.Value.Count() != v.Reading.Value.Count() || !got.ReceivedAt.Equal(acceptance.ReceivedAt) {
			return heldcost.ErrUnavailable
		}
	}
	arithmetic, err := fuel.Reconcile(v.Candidate)
	if err != nil {
		return heldcost.ErrUnavailable
	}
	if err := o.Store.InsertFuelingTx(ctx, db, scope, source, command, facts, arithmetic); err != nil {
		return err
	}
	if err := o.Costs.ProjectFuelingTx(ctx, db, scope, v.FuelingID, 1); err != nil {
		return err
	}
	return o.Store.CapturePricesTx(ctx, db, scope, v)
}
