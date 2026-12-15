package adapters

import (
	"context"
	"encoding/json"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgsupport"
	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type runner interface {
	Mutate(context.Context, admin.Mutation, func(context.Context, pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error)) (admin.MutationResult, error)
	MutateFresh(context.Context, admin.Mutation, func(context.Context, pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error)) (admin.MutationResult, error)
}
type OperatorStore struct {
	Pool   *pgxpool.Pool
	Audit  auditing.TransactionRunner
	Runner runner
}

func bind(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) error {
	var prior string
	if err := tx.QueryRow(ctx, "SELECT COALESCE(current_setting('anpfuel.org_id',true),'')").Scan(&prior); err != nil || prior != "" && prior != scope.OrgID().String() {
		return d.ErrDenied
	}
	if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('anpfuel.org_id',$1,true),pg_catalog.set_config('anpfuel.account_context','',true)", scope.OrgID().String()); err != nil {
		return app.ErrUnavailable
	}
	return lockCompany(ctx, tx, scope)
}
func (s OperatorStore) Inspect(ctx context.Context, scope kernel.OrgScope, m admin.Mutation, v app.OperatorInput) (admin.MutationResult, error) {
	var empty admin.MutationResult
	if s.Pool == nil || s.Audit == nil || s.Runner == nil {
		return empty, app.ErrUnavailable
	}
	if scope.Validate() != nil || m.TargetID != scope.OrgID().String() || m.TargetType != "organization" ||
		!audit.ValidID(m.SessionID) || !audit.ValidID(m.Key) || !auth.ValidHash(m.RequestHash) || m.Reason != app.Reason || v.Reason != app.Reason ||
		v.Schema != 1 || !d.ValidScope(v.Category, v.Minutes) {
		return empty, d.ErrInvalid
	}
	request := m.Action == app.RequestAction
	requestID := v.RequestID
	action := viewed
	run := s.Runner.Mutate
	if request {
		if requestID != "" || v.Revision != 1 {
			return empty, d.ErrInvalid
		}
		requestID = m.Key
		action = requested
		run = s.Runner.MutateFresh
	} else if m.Action != app.ViewAction || !audit.ValidID(requestID) || v.Revision != 2 {
		return empty, d.ErrInvalid
	}
	orgID := scope.OrgID().String()
	params := q.SupportBindingParams{OrgID: orgID, SessionID: m.SessionID}
	var diagnostic []byte
	result, err := run(ctx, m, func(ctx context.Context, tx pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error) {
		if e := bind(ctx, tx, scope); e != nil {
			return empty, nil, e
		}
		queries := q.New(tx)
		actor, e := live(ctx, queries, params)
		if e != nil {
			return empty, nil, e
		}
		event := audit.Event{Action: action, OperationID: m.Key, ActorID: actor.ActorID, TargetID: requestID, TargetType: target, RequestHash: m.RequestHash}
		replay, e := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			if request {
				now, e := queries.SupportNow(ctx)
				if e != nil {
					return e
				}
				return queries.AppendConsent(ctx, q.AppendConsentParams{OrgID: orgID, RequestID: requestID, OperationID: m.Key, GrantID: actor.GrantID, Revision: 1,
					State: string(d.Requested), RecordedAt: now, ExpiresAt: stamped(now.Time.Add(d.Window))})
			}
			row, e := current(ctx, queries, orgID, requestID)
			if e != nil {
				return e
			}
			check := func() error {
				current, e := live(ctx, queries, params)
				if e != nil {
					return e
				}
				now, e := queries.SupportNow(ctx)
				if e != nil {
					return e
				}
				if !consent(row).Permits(now.Time, current == actor && row.GrantID == actor.GrantID, true) {
					return d.ErrDenied
				}
				return nil
			}
			if e := check(); e != nil {
				return e
			}
			statements, e := batch(ctx, queries, orgID, row.BatchID)
			if e != nil {
				return e
			}
			if e := check(); e != nil {
				return e
			}
			diagnostic, e = json.Marshal(map[string]any{"category": d.Category, "request_id": requestID, "total": statements.Total,
				"unmatched": statements.Unmatched, "linked": statements.Total - statements.Unmatched, "expires_at": row.ExpiresAt.Time.UTC().Format(time.RFC3339Nano)})
			return e
		})
		if e != nil {
			return empty, nil, e
		}
		if replay {
			return empty, nil, d.ErrConflict
		}
		// Never cache diagnostics in admin_idempotency. The one-use receipt
		// survives a lost response without becoming a second read path.
		body, e := json.Marshal(map[string]any{"request_id": requestID})
		if e != nil {
			return empty, nil, e
		}
		return admin.MutationResult{Status: 200, Body: body}, []admin.AuditEvent{{Action: m.Action, TargetType: target, TargetID: requestID, Reason: app.Reason}}, nil
	})
	if err != nil {
		return empty, err
	}
	if !request {
		if result.Replayed || len(diagnostic) == 0 {
			return empty, d.ErrConflict
		}
		result.Body = diagnostic
	} else if result.Replayed {
		if e := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
			if e := lockCompany(ctx, tx, scope); e != nil {
				return e
			}
			_, e := live(ctx, q.New(tx), params)
			return e
		}); e != nil {
			return empty, e
		}
	}
	return result, nil
}
