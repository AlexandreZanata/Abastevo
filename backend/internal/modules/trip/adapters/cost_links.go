package adapters

import (
	"bytes"
	"context"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/trip"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
)

// CostLinks shares the trip transaction boundary, not the trip lifecycle proof.
type CostLinks struct{ Store *Store }

var _ app.CostLinks = CostLinks{}

func (c CostLinks) trip(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) (*q.Queries, string, error) {
	v := op.Snapshot()
	if source.Validate() != nil || v.OrgID != source.Scope.OrgID().String() || v.MembershipID != source.MembershipID ||
		v.EnrollmentID != source.EnrollmentID || v.OwnerAccountID != source.Actor.AccountID || v.APIOrigin != source.Origin ||
		(v.Type != "fueling.submit" && v.Type != "expense.submit") || len(v.SoftReferences) != 1 || v.SoftReferences[0].Type != "trip" {
		return nil, "", syncapp.ErrUnavailable
	}
	queries, _, err := c.Store.port(ctx, db, source.Scope)
	if err != nil {
		return nil, "", syncapp.ErrUnavailable
	}
	return queries, v.SoftReferences[0].ID, nil
}

func (c CostLinks) LinkOrHoldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, asset string) (*syncapp.Outcome, error) {
	queries, trip, err := c.trip(ctx, db, source, op)
	if err != nil || !canonicalID(asset) || c.Store.NewID == nil {
		return nil, syncapp.ErrUnavailable
	}
	v := op.Snapshot()
	n, err := queries.LinkTripCost(ctx, q.LinkTripCostParams{OrgID: v.OrgID, OperationID: op.ID(), TripID: trip, AssetID: asset, MembershipID: source.MembershipID, AccountID: source.Actor.AccountID})
	if err != nil || n > 1 {
		return nil, syncapp.ErrUnavailable
	}
	if n == 1 {
		return nil, nil
	}
	id, err := c.Store.NewID()
	if err != nil || !canonicalID(id) {
		return nil, syncapp.ErrUnavailable
	}
	n, err = queries.CreateOrphanCostReview(ctx, q.CreateOrphanCostReviewParams{OrgID: v.OrgID, OperationID: op.ID(), ReviewID: id})
	if err != nil || n != 1 {
		return nil, syncapp.ErrUnavailable
	}
	if err := queries.StoreOrphanCost(ctx, q.StoreOrphanCostParams{OrgID: v.OrgID, OperationID: op.ID(), ReviewID: id, AssetID: asset,
		EntityType: v.Entity.Type, EntityID: v.Entity.ID, CanonicalOperation: op.CanonicalBytes()}); err != nil {
		return nil, syncapp.ErrUnavailable
	}
	return &syncapp.Outcome{Result: protocol.AcceptedForReview, Code: app.OrphanReference, ReviewItemID: id}, nil
}

func (c CostLinks) CheckLinkTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) error {
	queries, trip, err := c.trip(ctx, db, source, op)
	if err != nil {
		return err
	}
	ok, err := queries.TripCostLinked(ctx, q.TripCostLinkedParams{OrgID: source.Scope.OrgID().String(), OperationID: op.ID(), TripID: trip})
	if err != nil || !ok {
		return syncapp.ErrUnavailable
	}
	return nil
}

func (c CostLinks) CheckHeldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, outcome syncapp.Outcome) error {
	queries, _, err := c.trip(ctx, db, source, op)
	if err != nil || outcome.Result != protocol.AcceptedForReview || outcome.Code != app.OrphanReference || outcome.EntityRevision != nil || !canonicalID(outcome.ReviewItemID) {
		return syncapp.ErrUnavailable
	}
	row, err := queries.ReadOrphanCost(ctx, q.ReadOrphanCostParams{OrgID: source.Scope.OrgID().String(), OperationID: op.ID(), AccountID: source.Actor.AccountID,
		MembershipID: source.MembershipID, EnrollmentID: source.EnrollmentID, Origin: source.Origin})
	if err != nil || row.ReviewID != outcome.ReviewItemID || !bytes.Equal(row.CanonicalOperation, op.CanonicalBytes()) {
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

// Never bypass the cost owner's current read authority on replay.
func (CostLinks) CheckOwnReceiptTx(context.Context, syncapp.DBTX, syncapp.Source, protocol.Operation) (bool, error) {
	return false, nil
}

func (c CostLinks) HasTripTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, kind, id string) (bool, error) {
	queries, _, err := c.Store.port(ctx, db, scope)
	if err != nil || !canonicalID(id) || (kind != "fueling" && kind != "expense") {
		return false, syncapp.ErrUnavailable
	}
	return queries.ReviewedCostHasTrip(ctx, q.ReviewedCostHasTripParams{OrgID: scope.OrgID().String(), EntityType: kind, EntityID: id})
}
