package adapters

import (
	"context"
	"errors"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	heldcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

type planHoldAuthority interface {
	ClassifyExpenseForPlanHoldTx(context.Context, syncapp.DBTX, kernel.OrgScope, syncapp.Source, string, time.Time) (app.Disposition, error)
}

// WithHeldCosts gives the direct expense owner its held path (B-BR-EMP-637).
func WithHeldCosts(handler syncapp.Handler, keeper heldcost.Keeper) (syncapp.Handler, error) {
	h, ok := handler.(*intakeHandler)
	if !ok || absent(keeper) {
		return nil, syncapp.ErrUnavailable
	}
	held := *h
	held.holds = keeper
	return &held, nil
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
		if _, err := authority.ClassifyExpenseForPlanHoldTx(ctx, borrowed, scope, source, v.AssetID, v.Declared.OccurredAt); err != nil {
			return syncapp.Outcome{}, denied(err)
		}
	}
	// The same root and asset locks as the ordinary intake.
	if _, err := h.lifecycle.MeterAssetDisposalTx(ctx, borrowed, scope, v.AssetID); errors.Is(err, fleetapp.ErrNotFound) {
		return malformed(), nil
	} else if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	facts, err := h.store.PrepareExpenseTx(ctx, borrowed, scope, source, command)
	if errors.Is(err, app.ErrNotFound) {
		return malformed(), nil
	}
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if facts.AssetState == "DRAFT" || facts.ExistingOperation != "" {
		return malformed(), nil
	}
	return h.hold(ctx, db, source, op, v.AssetID, code)
}

// HeldExpenses stores the original direct expense of an accepted operation.
type HeldExpenses struct {
	Store     app.Store
	Lifecycle app.Lifecycle
}

var _ heldcost.Owner = HeldExpenses{}

func (o HeldExpenses) prepare(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation) (app.Command, app.Prepared, string, error) {
	if absent(o.Store) || absent(o.Lifecycle) || db == nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	command, err := app.ParseOperationWithTrip(op)
	if err != nil {
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	}
	facts, err := o.Store.PrepareExpenseTx(ctx, db, scope, source, command)
	switch {
	case err != nil:
		return app.Command{}, app.Prepared{}, "", heldcost.ErrUnavailable
	case facts.ExistingOperation != "":
		return command, facts, heldcost.BlockedIdentity, nil
	case facts.AssetState == "DRAFT":
		return command, facts, heldcost.BlockedAsset, nil
	}
	return command, facts, "", nil
}

// BlockedTx names why the expense can no longer be stored.
func (o HeldExpenses) BlockedTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation) (string, error) {
	_, _, blocked, err := o.prepare(ctx, db, scope, source, op)
	return blocked, err
}

// AcceptHeldTx stores the expense at the original receipt. The record stays
// SUBMITTED for the normal review.
func (o HeldExpenses) AcceptHeldTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation, _ heldcost.Acceptance) error {
	command, facts, blocked, err := o.prepare(ctx, db, scope, source, op)
	if err != nil {
		return err
	}
	v, err := command.Snapshot()
	if err != nil {
		return heldcost.ErrUnavailable
	}
	if _, err := o.Lifecycle.MeterAssetDisposalTx(ctx, db, scope, v.AssetID); err != nil {
		return heldcost.ErrUnavailable
	}
	if blocked != "" {
		return heldcost.ErrUnacceptable
	}
	return o.Store.InsertDirectTx(ctx, db, scope, source, command, facts)
}
