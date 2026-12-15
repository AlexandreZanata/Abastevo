// Package adapters stores support consent and its scoped audit in one transaction.
package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgsupport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const target = "support.request"
const requested = "support.import.requested"
const viewed = "support.import.view"

var actions = map[d.Decision]string{d.Approve: "support.import.approved", d.Deny: "support.import.denied", d.End: "support.import.ended"}

func Definitions() []audit.Definition {
	defs := []audit.Definition{{Action: requested, TargetType: target}, {Action: viewed, TargetType: target}}
	for _, key := range []d.Decision{d.Approve, d.Deny, d.End} {
		defs = append(defs, audit.Definition{Action: actions[key], TargetType: target})
	}
	return defs
}

type Authority interface {
	CheckSupportTx(context.Context, pgx.Tx, kernel.OrgScope, org.CompanyActor, string, bool) error
}
type Store struct {
	Pool      *pgxpool.Pool
	Authority Authority
	Audit     auditing.TransactionRunner
}

func (s Store) transaction(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string, write bool, work func(pgx.Tx) error) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) {
		return org.ErrNotFound
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		verify := func() error { return s.Authority.CheckSupportTx(ctx, tx, scope, actor, member, write) }
		if err := verify(); err != nil {
			return err
		}
		if err := work(tx); err != nil {
			return err
		}
		return verify()
	})
}
func consent(row q.CurrentConsentRow) d.Consent {
	v := d.Consent{State: d.State(row.State), Revision: row.Revision, ExpiresAt: row.ExpiresAt.Time.UTC()}
	if v.State == d.Approved && row.Views > 0 {
		v.State = d.Active
	}
	return v
}
func (s Store) List(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string) ([]app.Session, []app.Batch, error) {
	items := []app.Session{}
	batches := []app.Batch{}
	err := s.transaction(ctx, scope, actor, member, false, func(tx pgx.Tx) error {
		queries := q.New(tx)
		orgID := scope.OrgID().String()
		rows, err := queries.CurrentConsent(ctx, q.CurrentConsentParams{OrgID: orgID})
		if err != nil {
			return err
		}
		now, err := queries.SupportNow(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			head := consent(row)
			items = append(items, app.Session{RequestID: row.RequestID, State: head.At(now.Time), Revision: head.Revision, ExpiresAt: head.ExpiresAt, BatchID: row.BatchID, Views: row.Views})
		}
		lines, err := queries.StatementExceptions(ctx, q.StatementExceptionsParams{OrgID: orgID})
		if err != nil {
			return err
		}
		for _, row := range lines {
			batches = append(batches, app.Batch{ID: row.BatchID, Total: row.Total, Unmatched: row.Unmatched, ConfirmedAt: row.ConfirmedAt.Time.UTC()})
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return items, batches, nil
}

func current(ctx context.Context, queries *q.Queries, orgID, requestID string) (q.CurrentConsentRow, error) {
	rows, err := queries.CurrentConsent(ctx, q.CurrentConsentParams{OrgID: orgID, RequestID: requestID})
	if err != nil {
		return q.CurrentConsentRow{}, err
	}
	if len(rows) != 1 {
		return q.CurrentConsentRow{}, org.ErrNotFound
	}
	return rows[0], nil
}
func stamped(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t.UTC(), Valid: true} }
func lockCompany(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) error {
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return app.ErrUnavailable
	}
	_, err := q.New(tx).LockSupportCompany(ctx, scope.OrgID().String())
	if errors.Is(err, pgx.ErrNoRows) {
		return org.ErrNotFound
	}
	return err
}

type operator struct{ GrantID, ActorID string }

func live(ctx context.Context, queries *q.Queries, params q.SupportBindingParams) (operator, error) {
	binding, err := queries.SupportBinding(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return operator{}, d.ErrDenied
	}
	if err != nil {
		return operator{}, err
	}
	id, err := queries.LiveOperator(ctx, q.LiveOperatorParams{SessionID: binding.SessionID, AssignmentID: binding.AssignmentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return operator{}, d.ErrDenied
	}
	return operator{GrantID: binding.GrantID, ActorID: id}, err
}
func batch(ctx context.Context, queries *q.Queries, orgID, id string) (q.StatementExceptionsRow, error) {
	if !audit.ValidID(id) {
		return q.StatementExceptionsRow{}, d.ErrInvalid
	}
	rows, err := queries.StatementExceptions(ctx, q.StatementExceptionsParams{OrgID: orgID, BatchID: id})
	if err != nil {
		return q.StatementExceptionsRow{}, err
	}
	if len(rows) != 1 {
		return q.StatementExceptionsRow{}, org.ErrNotFound
	}
	return rows[0], nil
}
func (s Store) Decide(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, operation string, revision int64, in app.Input) (bool, error) {
	if !audit.ValidID(in.RequestID) || !audit.ValidID(operation) || actions[in.Decision] == "" || revision < 1 {
		return false, d.ErrInvalid
	}
	var replayed bool
	err := s.transaction(ctx, scope, actor, member, true, func(tx pgx.Tx) error {
		if e := lockCompany(ctx, tx, scope); e != nil {
			return e
		}
		orgID := scope.OrgID().String()
		raw, e := json.Marshal([]any{1, orgID, member, revision, in})
		if e != nil {
			return e
		}
		sum := sha256.Sum256(raw)
		event := audit.Event{Action: actions[in.Decision], OperationID: operation, ActorID: actor.AccountID, TargetID: in.RequestID, TargetType: target, RequestHash: hex.EncodeToString(sum[:])}
		replayed, e = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			queries := q.New(tx)
			row, err := current(ctx, queries, orgID, in.RequestID)
			if err != nil {
				return err
			}
			if in.Decision == d.Approve {
				operator, err := live(ctx, queries, q.SupportBindingParams{OrgID: orgID, GrantID: row.GrantID})
				if err != nil {
					return err
				}
				if operator.ActorID == actor.AccountID {
					return d.ErrDenied
				}
				if _, err = batch(ctx, queries, orgID, in.BatchID); err != nil {
					return err
				}
			}
			now, err := queries.SupportNow(ctx)
			if err != nil {
				return err
			}
			next, err := consent(row).Decide(in.Decision, revision, now.Time, in.BatchID != "")
			if err != nil {
				return err
			}
			id := in.BatchID
			if in.Decision == d.End {
				id = row.BatchID
			}
			return queries.AppendConsent(ctx, q.AppendConsentParams{OrgID: orgID, RequestID: in.RequestID, OperationID: operation, GrantID: row.GrantID, Revision: next.Revision,
				State: string(next.State), BatchID: id, RecordedAt: now, ExpiresAt: stamped(next.ExpiresAt)})
		})
		return e
	})
	return replayed, err
}
