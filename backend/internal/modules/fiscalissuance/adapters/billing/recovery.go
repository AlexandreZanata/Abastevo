package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/settlement"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Refusals of an operator resolution (B-BR-FIS-111).
var (
	ErrCheckoutUnknown  = errors.New("the company has no such checkout reservation")
	ErrCheckoutEvidence = errors.New("the checkout has provider evidence, is already closed or cannot be read safely: reconcile it instead")
	ErrCheckoutWaiting  = errors.New("the checkout is younger than 88,200 seconds")
	ErrResolution       = errors.New("invalid checkout resolution")
)

const (
	resolvedAction = "fiscal.checkout.resolved"
	checkoutTarget = "fiscal.checkout"
)

// ResolutionReasons is a closed set: neither code can describe a payment.
var ResolutionReasons = []string{"link.unused", "session.expired"}

func ResolutionAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: resolvedAction, TargetType: checkoutTarget, Reasons: ResolutionReasons, RequireReason: true}}
}

type settled struct {
	state      string
	start, end int64
	renews     bool
	releasable bool // old enough and without payment evidence
}

const maxFacts = 1024

// settle reads one reservation of the company from the signed inbox and its
// optional operator resolution. It needs no billing configuration.
func settle(ctx context.Context, q *db.Queries, now int64, r db.CheckoutAttemptsRow) (settled, error) {
	history, err := q.StripeHistory(ctx, db.StripeHistoryParams{LinkDigest: r.LinkDigest, Reference: r.ReferenceDigest})
	if err != nil {
		return settled{}, err
	}
	if len(history) > maxFacts {
		return settled{state: settlement.Review, renews: true}, nil
	}
	observed := facts(history)
	if !boundHistory(r, history) {
		return settled{state: settlement.Review, renews: settlement.Renews(settlement.Review, observed)}, nil
	}
	issued := r.CreatedAt.Time.Unix()
	var out settled
	out.state, out.start, out.end = settlement.ResolveTerm(now, issued, r.ReferenceDigest, r.Plan, prices[r.Plan], observed)
	// An old reservation without a link cannot be matched to every later
	// completion, so no resolution may close it.
	if out.state == settlement.Review && r.LinkDigest != "" {
		out.releasable = settlement.Released(now, issued, now, observed)
		if r.ResolvedAt.Valid && settlement.Released(now, issued, r.ResolvedAt.Time.Unix(), observed) {
			out.state, out.releasable = settlement.Abandoned, false
		}
	}
	out.renews = settlement.Renews(out.state, observed)
	return out, nil
}

// Renewals answers for the organization lifecycle. It works with Fiscal
// billing switched off, because stored evidence still names a subscription.
type Renewals struct{}

// RenewsTx says whether any checkout is pending or may still be charged.
func (Renewals) RenewsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) (bool, error) {
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return false, err
	}
	q := db.New(tx)
	rows, err := q.CheckoutAttempts(ctx, scope.OrgID().String())
	if err != nil || len(rows) == 0 {
		return false, err
	}
	if len(rows) > maxCheckouts {
		return true, nil
	}
	now, err := q.FiscalClock(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		a, err := settle(ctx, q, now, r)
		if err != nil || a.renews {
			return a.renews, err
		}
	}
	return false, nil
}

// Resolution is one operator command. OperationID is reused only to retry it.
type Resolution struct {
	Scope                                   kernel.OrgScope
	Checkout, OperationID, Operator, Reason string
}

// Reservation is what an operator may see: no link, reference or member.
type Reservation struct {
	Checkout, Plan, State string
	AgeSeconds            int64
	Resolvable            bool
}

type auditTx interface {
	RecordChangeTx(context.Context, pgx.Tx, kernel.OrgScope, audit.Event, func(context.Context, pgx.Tx) error) (bool, error)
}

type Resolver struct {
	Pool  *pgxpool.Pool
	Audit auditTx
}

func (s Resolver) List(ctx context.Context, scope kernel.OrgScope) ([]Reservation, error) {
	if s.Pool == nil {
		return nil, ErrResolution
	}
	var out []Reservation
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		q := db.New(tx)
		rows, err := q.CheckoutAttempts(ctx, scope.OrgID().String())
		if err != nil {
			return err
		}
		now, err := q.FiscalClock(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			a, err := settle(ctx, q, now, r)
			if err != nil {
				return err
			}
			age := now - r.CreatedAt.Time.Unix()
			out = append(out, Reservation{Checkout: r.OperationID, Plan: r.Plan, State: a.state, AgeSeconds: age,
				Resolvable: a.releasable})
		}
		return nil
	})
	return out, err
}

func (s Resolver) Resolve(ctx context.Context, in Resolution) (bool, error) {
	if s.Pool == nil || s.Audit == nil || in.Scope.Validate() != nil || !audit.ValidID(in.Checkout) ||
		!audit.ValidID(in.OperationID) || !audit.ValidID(in.Operator) || in.Checkout == in.OperationID {
		return false, ErrResolution
	}
	hash := sha256.Sum256([]byte("fiscal.checkout.resolution.v1:" + in.Scope.OrgID().String() + ":" + in.Checkout + ":" + in.Reason))
	event := audit.Event{OperationID: in.OperationID, ActorID: in.Operator, Action: resolvedAction, TargetType: checkoutTarget,
		TargetID: in.Checkout, ReasonCode: in.Reason, RequestHash: hex.EncodeToString(hash[:])}
	var replayed bool
	err := database.WithOrgTx(ctx, s.Pool, in.Scope, func(tx pgx.Tx) error {
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, in.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			return resolve(ctx, db.New(tx), in)
		})
		return err
	})
	return replayed, err
}

func resolve(ctx context.Context, q *db.Queries, in Resolution) error {
	org := in.Scope.OrgID().String()
	rows, err := q.CheckoutAttempts(ctx, org)
	if err != nil {
		return err
	}
	now, err := q.FiscalClock(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.OperationID != in.Checkout {
			continue
		}
		if now-r.CreatedAt.Time.Unix() < settlement.AbandonAfterSeconds {
			return ErrCheckoutWaiting
		}
		a, err := settle(ctx, q, now, r)
		if err != nil {
			return err
		}
		if !a.releasable {
			return ErrCheckoutEvidence
		}
		n, err := q.ResolveCheckout(ctx, db.ResolveCheckoutParams{OrgID: org, CheckoutID: in.Checkout, OperationID: in.OperationID, Reason: in.Reason})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrCheckoutEvidence // a competing resolution won
		}
		return nil
	}
	return ErrCheckoutUnknown
}
