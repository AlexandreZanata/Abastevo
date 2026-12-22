package adapters

import (
	"bytes"
	"context"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/heldcost"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	membership "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The shared OFFL-008 resolution event: it carries the command digest, never
// the reason.
const (
	auditAction = "offl.review.resolved"
	auditTarget = "offl.review"
)

// Authority proves the queue's review permission over one held item, or over
// the organization root for the list, inside the owning transaction.
type Authority interface {
	CheckHeldCostTx(context.Context, pgx.Tx, kernel.OrgScope, app.Actor, string, string, app.Kind, bool) error
	// HeldCostReachTx proves the read of one queue and returns which held
	// items the reviewer may see (B-BR-EMP-700).
	HeldCostReachTx(context.Context, pgx.Tx, kernel.OrgScope, app.Actor, string, app.Kind) (permissions.Reach, error)
}

// Store is the company-session owner of both queues.
type Store struct {
	Pool               *pgxpool.Pool
	Authority          Authority
	Audit              auditing.TransactionRunner
	Fuelings, Expenses app.Owner
}

var _ app.Repository = (*Store)(nil)

func (s *Store) owner(entity string) app.Owner {
	if entity == fueling.EntityType {
		return s.Fuelings
	}
	return s.Expenses
}

func (s *Store) call(scope kernel.OrgScope, kind app.Kind, actor app.Actor, member string) error {
	if s == nil || s.Pool == nil || absent(s.Authority) || absent(s.Audit) || absent(s.Fuelings) || absent(s.Expenses) || len(kind.OperationTypes()) == 0 {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !canonicalID(member) {
		return app.ErrUnauthorized
	}
	return nil
}

// failure keeps domain, authority and application refusals and turns storage
// failures into not-found or unavailable answers.
func failure(ctx context.Context, err error) error {
	var pg *pgconn.PgError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, audit.ErrReused):
		return app.ErrOperationReused
	case errors.Is(err, pgx.ErrNoRows):
		return app.ErrNotFound
	case errors.As(err, &pg):
		return app.ErrUnavailable
	}
	return err
}

func finite(at pgtype.Timestamptz) (time.Time, bool) {
	return at.Time.UTC(), at.Valid && at.InfinityModifier == pgtype.Finite && !at.Time.IsZero()
}

// reviewer is the deciding person, compared with the author and responsible
// employee of every item.
type reviewer struct{ account, membership, employee string }

// held is one item with the signed operation and the source it arrived from.
type held struct {
	view   app.View
	op     protocol.Operation
	source syncapp.Source
}

func (s *Store) reviewer(ctx context.Context, queries *q.Queries, org string, actor app.Actor, member string) (reviewer, time.Time, error) {
	employee, err := queries.HeldCostReviewer(ctx, q.HeldCostReviewerParams{OrgID: org, MembershipID: member, AccountID: actor.AccountID})
	if err != nil || !canonicalID(employee) {
		return reviewer{}, time.Time{}, app.ErrUnauthorized
	}
	at, err := queries.HeldCostNow(ctx)
	now, ok := finite(at)
	if err != nil || !ok {
		return reviewer{}, time.Time{}, app.ErrUnavailable
	}
	return reviewer{account: actor.AccountID, membership: member, employee: employee}, now, nil
}

// operation rebuilds the exact signed operation from its retained bytes.
func operation(org string, row q.ReadHeldCostRow) (protocol.Operation, error) {
	binding, err := protocol.NewBinding(row.OwnerAccountID, row.ApiOrigin, org)
	if err != nil {
		return protocol.Operation{}, app.ErrUnavailable
	}
	op, err := protocol.ParseOperation(row.CanonicalOperation, binding)
	if err != nil || !bytes.Equal(op.CanonicalBytes(), row.CanonicalOperation) {
		return protocol.Operation{}, app.ErrUnavailable
	}
	v := op.Snapshot()
	if v.OperationID != row.OperationID || v.Type != row.OperationType || v.PayloadDigest != row.PayloadDigest || v.MembershipID != row.MembershipID || v.EnrollmentID != row.EnrollmentID {
		return protocol.Operation{}, app.ErrUnavailable
	}
	return op, nil
}

func pointer[T any](v T) *T { return &v }

// content projects the signed payload of one operation.
func content(op protocol.Operation) (cost app.Cost, asset, responsible string, err error) {
	v := op.Snapshot()
	cost.EntityID = v.Entity.ID
	switch v.Type {
	case fueling.OperationType:
		command, err := fueling.ParseOperationWithTrip(op)
		if err != nil {
			return app.Cost{}, "", "", app.ErrUnavailable
		}
		in, err := command.Snapshot()
		if err != nil {
			return app.Cost{}, "", "", app.ErrUnavailable
		}
		c := in.Candidate.Snapshot()
		product := c.Quantity.Product()
		cost.Product, cost.Unit, cost.Fill, cost.Payment, cost.Payer = string(product.Code()), string(product.Unit()), string(c.Fill), string(c.Payment), string(c.Payer)
		cost.Quantity, cost.Paid = pointer(c.Quantity.Amount()), pointer(c.Amounts.Snapshot().Paid)
		cost.PlaceName, cost.MissingReason = in.PlaceName, in.MissingReason
		if in.Reading != nil {
			cost.Reading = &app.Reading{Kind: string(in.Reading.Value.Kind()), Value: in.Reading.Value.Count()}
		}
		return cost, in.AssetID, in.ResponsibleID, nil
	case expense.OperationType:
		command, err := expense.ParseOperationWithTrip(op)
		if err != nil {
			return app.Cost{}, "", "", app.ErrUnavailable
		}
		in, err := command.Snapshot()
		if err != nil {
			return app.Cost{}, "", "", app.ErrUnavailable
		}
		cost.Category, cost.Payer, cost.Paid, cost.Company = in.Category, in.Payer, pointer(in.Paid), pointer(in.Company)
		return cost, in.AssetID, "", nil
	case fueling.CorrectOperation, fueling.CancelOperation:
		change, err := fueling.ParseAuthorChange(op)
		if err != nil {
			return app.Cost{}, "", "", app.ErrUnavailable
		}
		cost.Revision = pointer(change.Revision)
		if v.Type == fueling.CorrectOperation {
			cost.Quantity, cost.Paid, cost.Fill = pointer(change.Quantity), pointer(change.Paid), change.Fill
		} else if change.Reason != "" {
			cost.Reason = pointer(change.Reason)
		}
		return cost, "", "", nil
	}
	return app.Cost{}, "", "", app.ErrUnavailable
}

func (s *Store) person(ctx context.Context, queries *q.Queries, org, employee string) (app.Person, error) {
	row, err := queries.HeldCostPerson(ctx, q.HeldCostPersonParams{OrgID: org, ID: employee})
	if err != nil || !canonicalID(row.EmployeeID) {
		return app.Person{}, app.ErrUnavailable
	}
	return app.Person{EmployeeID: row.EmployeeID, Name: row.DisplayName}, nil
}

// read projects one item, its signed content, the trip it names and what the
// reader may do with it.
func (s *Store) read(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, kind app.Kind, id string, who reviewer, now time.Time) (held, error) {
	queries, org := q.New(tx), scope.OrgID().String()
	row, err := queries.ReadHeldCost(ctx, q.ReadHeldCostParams{OrgID: org, ID: id, OperationTypes: kind.OperationTypes()})
	if err != nil {
		return held{}, err
	}
	received, ok := finite(row.ReceivedAt)
	expires, okExpires := finite(row.ExpiresAt)
	op, err := operation(org, row)
	if err != nil || !ok || !okExpires {
		return held{}, app.ErrUnavailable
	}
	envelope := op.Snapshot()
	occurred, err := orgtime.ParseInstant(envelope.OccurredAt)
	if err != nil {
		return held{}, app.ErrUnavailable
	}
	cost, asset, responsible, err := content(op)
	if err != nil || asset != "" && asset != row.AssetID {
		return held{}, app.ErrUnavailable
	}
	view := app.View{ReviewItemID: row.ID, OperationID: row.OperationID, OperationType: row.OperationType, PayloadDigest: row.PayloadDigest, Code: row.Code, State: app.Open, Revision: 1,
		ReceivedAt: received, ExpiresAt: expires, Declared: orgtime.Declaration{OccurredAt: occurred, EntryZone: envelope.EntryZone, DeviceOffsetSeconds: envelope.DeviceOffsetSeconds},
		AssetID: row.AssetID, AssetLabel: row.AssetLabel, Author: app.Person{EmployeeID: row.AuthorEmployeeID, Name: row.AuthorName}, Cost: cost}
	view.Own = row.OwnerAccountID == who.account || row.MembershipID == who.membership || row.AuthorEmployeeID == who.employee
	if responsible != "" {
		person, err := s.person(ctx, queries, org, responsible)
		if err != nil {
			return held{}, err
		}
		view.Responsible = &person
		view.Own = view.Own || person.EmployeeID == who.employee
	}
	if len(envelope.SoftReferences) == 1 && envelope.SoftReferences[0].Type == "trip" {
		trip := app.Trip{TripID: envelope.SoftReferences[0].ID}
		if trip.Linkable, err = queries.HeldCostTripLinkable(ctx, q.HeldCostTripLinkableParams{OrgID: org, TripID: trip.TripID, AssetID: row.AssetID, MembershipID: row.MembershipID}); err != nil {
			return held{}, err
		}
		view.Trip = &trip
	}
	if !now.Before(expires) {
		view.State = app.Expired
	}
	if row.OperationType == fueling.CorrectOperation || row.OperationType == fueling.CancelOperation {
		view.Blocked = app.BlockedChange
	}
	if len(row.CanonicalResolution) > 0 {
		resolution, err := protocol.ParseReviewResolution(row.CanonicalResolution)
		if err != nil || !bytes.Equal(resolution.CanonicalBytes(), row.CanonicalResolution) || resolution.Snapshot().Outcome != row.Outcome {
			return held{}, app.ErrUnavailable
		}
		view.Resolution, view.Revision, view.State = &resolution, 2, app.Refused
		if row.Outcome == protocol.ReviewAccepted {
			view.State = app.Accepted
		}
	}
	// The stored operation names its whole source; only a transport request
	// carries a device proof, so this value is never validated as one.
	source := syncapp.Source{Scope: scope, Origin: row.ApiOrigin, Actor: membership.DeviceActor{AccountID: row.OwnerAccountID}, MembershipID: row.MembershipID, EnrollmentID: row.EnrollmentID}
	if view.Resolution == nil && view.Blocked == "" {
		taken, err := queries.HeldCostIdentityTaken(ctx, q.HeldCostIdentityTakenParams{OrgID: org, EntityType: envelope.Entity.Type, EntityID: envelope.Entity.ID, OperationID: row.OperationID})
		if err != nil {
			return held{}, err
		}
		if taken {
			view.Blocked = app.BlockedIdentity
		} else if view.Blocked, err = s.owner(envelope.Entity.Type).BlockedTx(ctx, syncapp.Borrow(tx), scope, source, op); err != nil {
			return held{}, err
		}
	}
	if view.Validate(kind) != nil {
		return held{}, app.ErrUnavailable
	}
	return held{view: view, op: op, source: source}, nil
}

// ListHeldCosts returns one queue within the reviewer's reach, oldest
// identifier first.
func (s *Store) ListHeldCosts(ctx context.Context, scope kernel.OrgScope, kind app.Kind, actor app.Actor, member string, filter app.Filter) (app.Page, error) {
	if err := s.call(scope, kind, actor, member); err != nil {
		return app.Page{}, err
	}
	if err := filter.Validate(); err != nil {
		return app.Page{}, err
	}
	org := scope.OrgID().String()
	page := app.Page{Items: []app.View{}}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		return access.WithinReach(func() (permissions.Reach, error) {
			return s.Authority.HeldCostReachTx(ctx, tx, scope, actor, member, kind)
		}, func(reach permissions.Reach) error {
			queries := q.New(tx)
			who, now, err := s.reviewer(ctx, queries, org, actor, member)
			if err != nil {
				return err
			}
			ids, err := queries.ListHeldCostIDs(ctx, q.ListHeldCostIDsParams{OrgID: org, OperationTypes: kind.OperationTypes(), AfterID: filter.AfterID, State: filter.State,
				ReachAll: reach.All, ReachUnits: reach.Units, ReachCostCentres: reach.CostCentres, ReachAssets: reach.Assets, ReachTeams: reach.Teams,
				At: pgtype.Timestamptz{Time: now, Valid: true}, RowLimit: int32(filter.Limit)})
			if err != nil {
				return err
			}
			for _, id := range ids {
				item, err := s.read(ctx, tx, scope, kind, id, who, now)
				if err != nil {
					return err
				}
				page.Items = append(page.Items, item.view)
			}
			if len(ids) == filter.Limit {
				page.NextID = ids[len(ids)-1]
			}
			return nil
		})
	})
	if err != nil {
		return app.Page{}, failure(ctx, err)
	}
	return page, nil
}

// ReadHeldCost returns one item to a reviewer covering its structure.
func (s *Store) ReadHeldCost(ctx context.Context, scope kernel.OrgScope, kind app.Kind, actor app.Actor, member, id string) (app.View, error) {
	if err := s.call(scope, kind, actor, member); err != nil {
		return app.View{}, err
	}
	if !canonicalID(id) {
		return app.View{}, app.ErrNotFound
	}
	var item held
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckHeldCostTx(ctx, tx, scope, actor, member, id, kind, false); err != nil {
			return err
		}
		who, now, err := s.reviewer(ctx, q.New(tx), scope.OrgID().String(), actor, member)
		if err != nil {
			return err
		}
		if item, err = s.read(ctx, tx, scope, kind, id, who, now); err != nil {
			return err
		}
		return s.Authority.CheckHeldCostTx(ctx, tx, scope, actor, member, id, kind, false)
	})
	if err != nil {
		return app.View{}, failure(ctx, err)
	}
	return item.view, nil
}

// ResolveHeldCost applies one decision: authority, the item lock, replay by
// operation, the rule, then the resolution, an accepted record with its one
// readiness effect and one audit event, and authority again.
func (s *Store) ResolveHeldCost(ctx context.Context, scope kernel.OrgScope, kind app.Kind, actor app.Actor, member string, command app.Decision) (protocol.ReviewResolution, bool, error) {
	if err := s.call(scope, kind, actor, member); err != nil {
		return protocol.ReviewResolution{}, false, err
	}
	in, err := command.Snapshot()
	if err != nil {
		return protocol.ReviewResolution{}, false, err
	}
	digest := command.Digest(scope, kind)
	if digest == "" {
		return protocol.ReviewResolution{}, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	bound := audit.Event{OperationID: in.OperationID, ActorID: actor.AccountID, Action: auditAction, TargetType: auditTarget, TargetID: in.ReviewItemID, RequestHash: digest}
	var result protocol.ReviewResolution
	replay := false
	check := func(tx pgx.Tx) error {
		return s.Authority.CheckHeldCostTx(ctx, tx, scope, actor, member, in.ReviewItemID, kind, true)
	}
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		queries := q.New(tx)
		if _, err := queries.LockHeldCost(ctx, q.LockHeldCostParams{OrgID: org, ID: in.ReviewItemID}); err != nil {
			return err
		}
		old, err := queries.HeldCostDecisionReceipt(ctx, q.HeldCostDecisionReceiptParams{OrgID: org, ID: in.OperationID})
		if err == nil {
			if old.RequestHash != digest || old.ReviewerAccountID != actor.AccountID || old.ReviewItemID != in.ReviewItemID {
				return app.ErrOperationReused
			}
			if result, err = protocol.ParseReviewResolution(old.CanonicalResolution); err != nil || !bytes.Equal(result.CanonicalBytes(), old.CanonicalResolution) {
				return app.ErrUnavailable
			}
			replay = true
			return check(tx)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		who, now, err := s.reviewer(ctx, queries, org, actor, member)
		if err != nil {
			return err
		}
		item, err := s.read(ctx, tx, scope, kind, in.ReviewItemID, who, now)
		if err != nil {
			return err
		}
		if err := app.Decide(item.view, in); err != nil {
			return err
		}
		if item.view.Responsible != nil {
			// B-BR-EMP-725: nor a held cost of the person behind a delegation.
			free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, in.ReviewItemID, item.view.Responsible.EmployeeID)
			if err != nil {
				return err
			}
			if !free {
				return review.ErrSelfApproval
			}
		}
		repeated, err := s.Audit.RecordChangeTx(ctx, tx, scope, bound, func(ctx context.Context, tx pgx.Tx) error {
			if err := check(tx); err != nil {
				return err
			}
			return s.apply(ctx, tx, scope, actor, who, item, in, digest, &result)
		})
		if err != nil {
			return err
		}
		if repeated {
			return app.ErrUnavailable
		}
		return check(tx)
	})
	if err != nil {
		return protocol.ReviewResolution{}, false, failure(ctx, err)
	}
	return result, replay, nil
}

func (s *Store) apply(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, who reviewer, item held, in app.DecisionInput, digest string, result *protocol.ReviewResolution) error {
	queries, org, view := q.New(tx), scope.OrgID().String(), item.view
	stamp, err := queries.HeldCostNow(ctx)
	at, ok := finite(stamp)
	if err != nil || !ok {
		return app.ErrUnavailable
	}
	accept := in.Decision == app.Accept
	value := protocol.ReviewResolutionSnapshot{OperationID: view.OperationID, PayloadDigest: view.PayloadDigest, ReviewItemID: view.ReviewItemID, ResolutionID: in.OperationID,
		ReviewRevision: 2, Outcome: protocol.ReviewRefused, Reason: in.Reason, ResolvedAt: orgtime.FormatInstant(at)}
	params := q.InsertHeldCostResolutionParams{OrgID: org, ID: in.OperationID, ReviewItemID: view.ReviewItemID, ExpectedRevision: in.ExpectedRevision, Outcome: protocol.ReviewRefused, Reason: in.Reason,
		ReviewerAccountID: who.account, ReviewerMembershipID: who.membership, ReviewerEmployeeID: who.employee, ReviewerSessionID: actor.SessionID, RequestHash: digest,
		ResolvedAt: pgtype.Timestamptz{Time: at, Valid: true}}
	if accept {
		value.Outcome, value.EntityRevision = protocol.ReviewAccepted, pointer(int64(1))
		params.Outcome, params.EntityRevision = protocol.ReviewAccepted, pgtype.Int8{Int64: 1, Valid: true}
		if item.op.Snapshot().Type == fueling.OperationType {
			command, err := fueling.ParseOperationWithTrip(item.op)
			if err != nil {
				return app.ErrUnavailable
			}
			if v, err := command.Snapshot(); err != nil {
				return app.ErrUnavailable
			} else if v.Reading != nil {
				params.ReadingID = v.Reading.ReadingID
			}
		}
	}
	resolution, err := protocol.NewReviewResolution(value)
	if err != nil {
		return app.ErrUnavailable
	}
	params.CanonicalResolution = resolution.CanonicalBytes()
	if err := queries.InsertHeldCostResolution(ctx, params); err != nil {
		return err
	}
	if accept {
		// The resolution comes first: the record, its reading and its effect are
		// admitted only under an accepted one.
		if err := s.owner(item.op.Snapshot().Entity.Type).AcceptHeldTx(ctx, syncapp.Borrow(tx), scope, item.source, item.op, app.Acceptance{ResolutionID: in.OperationID, ReceivedAt: view.ReceivedAt}); err != nil {
			return err
		}
		if view.Trip != nil && view.Trip.Linkable {
			if err := queries.LinkAcceptedCostTrip(ctx, q.LinkAcceptedCostTripParams{OrgID: org, OperationID: view.OperationID, TripID: view.Trip.TripID}); err != nil {
				return err
			}
		}
		if err := queries.InsertHeldCostEffect(ctx, q.InsertHeldCostEffectParams{OrgID: org, OperationID: view.OperationID}); err != nil {
			return err
		}
	}
	*result = resolution
	return nil
}
