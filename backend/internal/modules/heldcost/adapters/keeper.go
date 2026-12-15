// Package adapters persists held fuelings and direct expenses and their one
// company decision (B-BR-EMP-637, EDR-401).
package adapters

import (
	"bytes"
	"context"
	"errors"
	"reflect"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/heldcost"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

func canonicalID(raw string) bool {
	v, err := kernel.ParseOrgID(raw)
	return err == nil && v.String() == raw
}

func absent(value any) bool {
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

// Keeper is the append-only owner of `org_held_costs`.
type Keeper struct{ NewID func() (string, error) }

var _ app.Keeper = Keeper{}

// source proves that the operation belongs to the transport source and is one
// of the two costs the keeper may hold.
func (k Keeper) source(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) (*q.Queries, protocol.Envelope, error) {
	v := op.Snapshot()
	if db == nil || source.Validate() != nil || v.OrgID != source.Scope.OrgID().String() || v.MembershipID != source.MembershipID ||
		v.EnrollmentID != source.EnrollmentID || v.OwnerAccountID != source.Actor.AccountID || v.APIOrigin != source.Origin || !op.SupportsSchema() ||
		v.Type != v.Entity.Type+".submit" || v.Entity.Type != "fueling" && v.Entity.Type != "expense" {
		return nil, v, syncapp.ErrUnavailable
	}
	borrowed := syncapp.Borrow(db)
	if err := database.ValidateOrgDBTX(ctx, borrowed, source.Scope); err != nil {
		return nil, v, syncapp.ErrUnavailable
	}
	return q.New(borrowed), v, nil
}

// HoldTx stores one review item and the exact signed operation. A record
// identity another operation already reserved is malformed work.
func (k Keeper) HoldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, asset, code string) (syncapp.Outcome, error) {
	queries, v, err := k.source(ctx, db, source, op)
	if err != nil || !canonicalID(asset) || k.NewID == nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	org := v.OrgID
	taken, err := queries.HeldCostIdentityReserved(ctx, q.HeldCostIdentityReservedParams{OrgID: org, EntityType: v.Entity.Type, EntityID: v.Entity.ID})
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if taken {
		return syncapp.Outcome{Result: protocol.Rejected, Code: "MALFORMED"}, nil
	}
	id, err := k.NewID()
	if err != nil || !canonicalID(id) {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	created, err := queries.CreateHeldCostReview(ctx, q.CreateHeldCostReviewParams{OrgID: org, OperationID: op.ID(), ReviewID: id, Code: code})
	if err != nil || created != 1 {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if err := queries.InsertHeldCost(ctx, q.InsertHeldCostParams{OrgID: org, ReviewID: id, OperationID: op.ID(), EntityType: v.Entity.Type, EntityID: v.Entity.ID,
		AssetID: asset, CanonicalOperation: op.CanonicalBytes()}); err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	return syncapp.Outcome{Result: protocol.AcceptedForReview, Code: code, ReviewItemID: id}, nil
}

func (k Keeper) own(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) (q.ReadOwnHeldCostRow, bool, error) {
	queries, v, err := k.source(ctx, db, source, op)
	if err != nil {
		return q.ReadOwnHeldCostRow{}, false, err
	}
	row, err := queries.ReadOwnHeldCost(ctx, q.ReadOwnHeldCostParams{OrgID: v.OrgID, OperationID: op.ID(), MembershipID: source.MembershipID,
		AccountID: source.Actor.AccountID, EnrollmentID: source.EnrollmentID, Origin: source.Origin})
	if errors.Is(err, pgx.ErrNoRows) {
		return q.ReadOwnHeldCostRow{}, false, nil
	}
	if err != nil || !bytes.Equal(row.CanonicalOperation, op.CanonicalBytes()) {
		return q.ReadOwnHeldCostRow{}, false, syncapp.ErrUnavailable
	}
	return row, true, nil
}

// CheckHeldTx proves the stored item, the signed bytes and, after the first
// commit, the stored receipt of one held outcome.
func (k Keeper) CheckHeldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, outcome syncapp.Outcome) error {
	row, ok, err := k.own(ctx, db, source, op)
	if err != nil || !ok || outcome.Result != protocol.AcceptedForReview || outcome.EntityRevision != nil || row.ReviewID != outcome.ReviewItemID || row.Code != outcome.Code {
		return syncapp.ErrUnavailable
	}
	if len(row.CanonicalAck) > 0 {
		ack, err := protocol.ParseAcknowledgement(row.CanonicalAck, op)
		if err != nil || ack.Result() != outcome.Result || ack.Code() != outcome.Code || ack.Snapshot().ReviewItemID != row.ReviewID {
			return syncapp.ErrUnavailable
		}
	}
	return nil
}

// CheckOwnReceiptTx lets the same member device read its own held receipt
// again: the rights it lost are the reason the cost is held.
func (k Keeper) CheckOwnReceiptTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) (bool, error) {
	row, ok, err := k.own(ctx, db, source, op)
	if err != nil || !ok || len(row.CanonicalAck) == 0 {
		return false, err
	}
	ack, err := protocol.ParseAcknowledgement(row.CanonicalAck, op)
	if err != nil || ack.Result() != protocol.AcceptedForReview || ack.Code() != row.Code || ack.Snapshot().ReviewItemID != row.ReviewID {
		return false, syncapp.ErrUnavailable
	}
	return true, nil
}
