package adapters

import (
	"bytes"
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
)

type authorHandler struct {
	prices    app.PriceRecorder
	kind      string
	authority app.Authority
	newID     func() (string, error)
}

func NewAuthorHandler(kind string, authority app.Authority, newID func() (string, error), prices app.PriceRecorder) (syncapp.Handler, error) {
	if kind != app.CorrectOperation && kind != app.CancelOperation || absent(authority) || newID == nil || absent(prices) {
		return nil, syncapp.ErrUnavailable
	}
	return &authorHandler{kind: kind, authority: authority, newID: newID, prices: prices}, nil
}

func (h *authorHandler) Descriptor() syncapp.Descriptor {
	return syncapp.Descriptor{Type: h.kind, Schema: 1, WritePolicy: app.Policy(app.RecordAction), ReadPolicy: app.Policy(app.ReadAction),
		TerminalResults: []string{protocol.Accepted, protocol.Rejected, protocol.AcceptedForReview}}
}
func (h *authorHandler) ReviewProof() syncapp.ReviewProof { return h }

type authorRequest struct {
	queries *q.Queries
	status  q.FuelingAuthorStatusRow
	change  app.AuthorChange
}

// The owner comes from the original sealed operation, never the new payload.
// Admission, final confirmation and receipt replays each prove current access.
func (h *authorHandler) request(ctx context.Context, db syncapp.DBTX, s syncapp.Source, op protocol.Operation, mode syncapp.Mode, lock bool) (authorRequest, error) {
	db = syncapp.Borrow(db)
	if h == nil || db == nil || ctx == nil || s.Validate() != nil || (mode != syncapp.ReadReceipt && mode != syncapp.Write) ||
		database.ValidateOrgDBTX(ctx, db, s.Scope) != nil {
		return authorRequest{}, syncapp.ErrUnavailable
	}
	v := op.Snapshot()
	if v.Type != h.kind || v.OwnerAccountID != s.Actor.AccountID || v.MembershipID != s.MembershipID || v.EnrollmentID != s.EnrollmentID ||
		v.OrgID != s.Scope.OrgID().String() || v.APIOrigin != s.Origin {
		return authorRequest{}, syncapp.SourceDenied(orgapi.NotFound)
	}
	c, err := app.ParseAuthorChange(op)
	if err != nil {
		if err := h.authority.CheckFuelingTx(ctx, db, s.Scope, s, app.Target{}, action(mode)); err != nil {
			return authorRequest{}, denied(err)
		}
		return authorRequest{}, app.ErrMalformed
	}
	queries := q.New(db)
	if lock {
		if _, err := queries.LockFuelingAuthorRoot(ctx, v.OrgID); err != nil {
			return authorRequest{}, syncapp.ErrUnavailable
		}
	}
	status, err := queries.FuelingAuthorStatus(ctx, q.FuelingAuthorStatusParams{OrgID: v.OrgID, FuelingID: v.Entity.ID, MembershipID: v.MembershipID, AccountID: v.OwnerAccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return authorRequest{}, syncapp.SourceDenied(orgapi.NotFound)
	}
	if err != nil {
		return authorRequest{}, syncapp.ErrUnavailable
	}
	target := app.Target{FuelingID: v.Entity.ID, AssetID: status.AssetID, UnitID: status.UnitID, CostCentreID: status.CostCentreID}
	if err := h.authority.CheckFuelingTx(ctx, db, s.Scope, s, target, action(mode)); err != nil {
		return authorRequest{}, denied(err)
	}
	return authorRequest{queries: queries, status: status, change: c}, nil
}

func (h *authorHandler) Admit(ctx context.Context, db syncapp.DBTX, s syncapp.Source, op protocol.Operation, mode syncapp.Mode) error {
	_, err := h.request(ctx, db, s, op, mode, false)
	if errors.Is(err, app.ErrMalformed) {
		return nil
	}
	return err
}

func (h *authorHandler) Apply(ctx context.Context, db syncapp.DBTX, s syncapp.Source, op protocol.Operation) (syncapp.Outcome, error) {
	r, err := h.request(ctx, db, s, op, syncapp.Write, true)
	if errors.Is(err, app.ErrMalformed) {
		return malformed(), nil
	}
	if err != nil {
		return syncapp.Outcome{}, err
	}
	v, c := op.Snapshot(), r.change
	history, view, err := reviewContext(ctx, r.queries, v.OrgID, v.Entity.ID)
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	actor := review.Identity{Accounts: []string{v.OwnerAccountID}, Memberships: []string{v.MembershipID}, Employees: []string{r.status.EmployeeID}}
	entry, err := c.Next(history, review.Facts{Actor: actor, Author: actor, Permitted: true})
	if errors.Is(err, review.ErrConflict) {
		return h.hold(ctx, r, op, view.Sequence, "STALE_REVISION")
	}
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if r.status.PeriodLocked {
		return h.hold(ctx, r, op, view.Sequence, "PERIOD_LOCKED")
	}
	if c.ReceiptID != "" {
		linked, err := r.queries.AuthorReceiptLinked(ctx, q.AuthorReceiptLinkedParams{OrgID: v.OrgID, Member: v.MembershipID, DocumentID: c.ReceiptID, FuelingID: v.Entity.ID})
		if err != nil {
			return syncapp.Outcome{}, syncapp.ErrUnavailable
		}
		if !linked {
			return syncapp.Outcome{}, syncapp.SourceDenied(orgapi.NotFound)
		}
	}
	if err := r.queries.AppendFuelingChange(ctx, q.AppendFuelingChangeParams{OrgID: v.OrgID, FuelingID: v.Entity.ID, Seq: view.Sequence + 1,
		Kind: string(entry.Kind), Revision: entry.Revision, State: string(entry.State), Reason: c.Reason, Member: v.MembershipID,
		OperationID: op.ID(), Quantity: c.Quantity, Paid: c.Paid, Fill: c.Fill, DocumentID: c.ReceiptID}); err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if h.kind == app.CorrectOperation {
		if err := h.prices.CaptureTx(ctx, db, s.Scope, app.PriceBasis{ID: v.Entity.ID, Revision: entry.Revision, Quantity: c.Quantity, Paid: c.Paid}); err != nil {
			return syncapp.Outcome{}, syncapp.ErrUnavailable
		}
	}
	return syncapp.Outcome{Result: protocol.Accepted, EntityRevision: &entry.Revision}, nil
}

func (h *authorHandler) Confirm(ctx context.Context, db syncapp.DBTX, s syncapp.Source, op protocol.Operation, mode syncapp.Mode, out syncapp.Outcome) error {
	r, err := h.request(ctx, db, s, op, mode, false)
	if errors.Is(err, app.ErrMalformed) && out.Result == protocol.Rejected && (out.Code == "MALFORMED" || out.Code == "OPERATION_ID_REUSED") {
		return nil
	}
	if err != nil {
		return err
	}
	if out.Result == protocol.Rejected && out.Code == "OPERATION_ID_REUSED" {
		return nil
	}
	if out.Result == protocol.AcceptedForReview {
		return h.CheckHeldTx(ctx, db, s, op, out)
	}
	v, c := op.Snapshot(), r.change
	rev := c.Revision
	if c.Kind == review.Resubmit {
		rev++
	}
	if out.Result != protocol.Accepted || out.EntityRevision == nil || *out.EntityRevision != rev || out.Code != "" || !syncapp.ValidReceiptWarnings(out.Warnings) {
		return syncapp.ErrUnavailable
	}
	ok, err := r.queries.FuelingChangeMatches(ctx, q.FuelingChangeMatchesParams{OrgID: v.OrgID, FuelingID: v.Entity.ID, Member: v.MembershipID,
		OperationID: op.ID(), Kind: string(c.Kind), Revision: rev, Reason: c.Reason, Quantity: c.Quantity, Paid: c.Paid, Fill: c.Fill, DocumentID: c.ReceiptID})
	if err != nil || !ok {
		return syncapp.ErrUnavailable
	}
	return nil
}

func (h *authorHandler) hold(ctx context.Context, r authorRequest, op protocol.Operation, seq int64, code string) (syncapp.Outcome, error) {
	id, err := h.newID()
	if err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	v := op.Snapshot()
	n, err := r.queries.CreateFuelingChangeReview(ctx, q.CreateFuelingChangeReviewParams{OrgID: v.OrgID, OperationID: op.ID(), Code: code, ReviewID: id})
	if err != nil || n != 1 {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	if err := r.queries.StoreFuelingChangeHold(ctx, q.StoreFuelingChangeHoldParams{OrgID: v.OrgID, FuelingID: v.Entity.ID,
		OperationID: op.ID(), ReviewID: id, Revision: r.change.Revision, Seq: seq, CanonicalOperation: op.CanonicalBytes()}); err != nil {
		return syncapp.Outcome{}, syncapp.ErrUnavailable
	}
	return syncapp.Outcome{Result: protocol.AcceptedForReview, Code: code, ReviewItemID: id}, nil
}

func (h *authorHandler) CheckHeldTx(ctx context.Context, db syncapp.DBTX, s syncapp.Source, op protocol.Operation, out syncapp.Outcome) error {
	db = syncapp.Borrow(db)
	if db == nil || s.Validate() != nil || database.ValidateOrgDBTX(ctx, db, s.Scope) != nil || op.Snapshot().Type != h.kind ||
		out.Result != protocol.AcceptedForReview || out.EntityRevision != nil || (out.Code != "STALE_REVISION" && out.Code != "PERIOD_LOCKED") {
		return syncapp.ErrUnavailable
	}
	row, err := q.New(db).ReadFuelingChangeHold(ctx, q.ReadFuelingChangeHoldParams{OrgID: s.Scope.OrgID().String(), OperationID: op.ID(),
		AccountID: s.Actor.AccountID, MembershipID: s.MembershipID, EnrollmentID: s.EnrollmentID, Origin: s.Origin})
	if err != nil || row.ReviewID != out.ReviewItemID || row.Code != out.Code || !bytes.Equal(row.CanonicalOperation, op.CanonicalBytes()) {
		return syncapp.ErrUnavailable
	}
	if len(row.CanonicalAck) > 0 {
		ack, err := protocol.ParseAcknowledgement(row.CanonicalAck, op)
		if err != nil || ack.Result() != out.Result || ack.Code() != out.Code || ack.Snapshot().ReviewItemID != row.ReviewID {
			return syncapp.ErrUnavailable
		}
	}
	return nil
}

// A retained attempt does not bypass the current own-record selector.
func (*authorHandler) CheckOwnReceiptTx(context.Context, syncapp.DBTX, syncapp.Source, protocol.Operation) (bool, error) {
	return false, nil
}
