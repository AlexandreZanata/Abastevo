package adapters

import (
	"context"
	"errors"
	"slices"
	"strings"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// Each admission belongs only to the copy of Store passed to one
// invocation. Keep ordinary workspace methods on the caller's transaction.
type admission struct {
	tx                  pgx.Tx
	principal           app.Principal
	policy              access.Policy
	clientID, operation string
	status              app.Status
	called, replayed    bool
}

func (a *admission) once(p app.Principal, policy access.Policy, work func(pgx.Tx) error) error {
	if a.tx == nil || a.called || p.Scope != a.principal.Scope || p.Member != a.principal.Member || p.Actor.AccountID != a.principal.Actor.AccountID || policy != a.policy {
		return app.ErrForbidden
	}
	a.called = true
	return work(a.tx)
}

type operatingPort struct{ app.Operations }

func (s Store) Execute(ctx context.Context, req app.SignedRequest, run app.Invoke) (app.MachineResult, error) {
	if s.Pool == nil || s.Authority == nil || s.Billing == nil || s.Audit == nil || s.admitted != nil || run == nil {
		return app.MachineResult{}, app.ErrUnavailable
	}
	scope := client.RequiredScope(req.Action)
	if scope == "" || req.Scope.Validate() != nil || !audit.ValidID(req.Proof.Client) || !audit.ValidID(req.Proof.Request) {
		return app.MachineResult{}, app.ErrUnauthorized
	}
	write := strings.HasSuffix(scope, ".write")
	policy := app.Policy(write)
	if strings.HasPrefix(scope, "cash.") || strings.HasPrefix(scope, "schedule.") {
		policy = app.CashPolicy(write)
	}
	var out app.MachineResult
	var refused error
	err := database.WithOrgTx(ctx, s.Pool, req.Scope, func(tx pgx.Tx) error {
		q := db.New(tx)
		org := req.Scope.OrgID().String()
		key := db.FiscalClientProofParams{OrgID: org, ClientID: req.Proof.Client}
		row, err := q.FiscalClientProof(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if !req.Proof.Verify(row.PublicKey, req.Origin, req.Path(), req.Body) {
			return app.ErrUnauthorized
		}
		if !slices.Contains(row.Scopes, scope) {
			return app.ErrForbidden
		}
		if err = s.Authority.CheckMandateTx(ctx, tx, req.Scope, row.AccountID, row.OwnerID, policy); err != nil {
			return err
		}
		// The immutable grant may have expired or been revoked while acquiring
		// the organization lock. A later OWNER assignment is a different mandate.
		if _, err = q.FiscalClientProof(ctx, key); errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if _, err = q.FiscalOwnerMandate(ctx, db.FiscalOwnerMandateParams{OrgID: org, OwnerID: row.OwnerID, AssignmentID: row.AssignmentID}); errors.Is(err, pgx.ErrNoRows) {
			return app.ErrForbidden
		}
		if err != nil {
			return err
		}
		now, err := q.FiscalClock(ctx)
		if err != nil {
			return err
		}
		if !req.Proof.Current(now) {
			return app.ErrUnauthorized
		}
		state, err := s.Billing.StatusTx(ctx, tx, req.Scope)
		if err != nil {
			return err
		}
		usage := allowance(state)
		if !usage.Enabled || now < usage.TermStart || now >= usage.TermEnd {
			return app.ErrForbidden
		}
		seen, err := q.FiscalRequestSeen(ctx, db.FiscalRequestSeenParams{OrgID: org, ClientID: key.ClientID, RequestID: req.Proof.Request})
		if err != nil {
			return err
		}
		if seen {
			return app.ErrConflict
		}
		if err = q.ExpireFiscalAttempts(ctx, org); err != nil {
			return err
		}
		n, err := q.ReserveFiscalAttempt(ctx, db.ReserveFiscalAttemptParams{OrgID: org, ClientID: key.ClientID, RequestID: req.Proof.Request})
		if err != nil {
			return err
		}
		if n != 1 {
			return app.ErrConflict
		}
		// A full term cannot serve a new read. Keep its proof reservation,
		// skip ledger work and leave the final atomic charge to decide races.
		// Writes must still reach the audit lookup to recover lost receipts.
		if !write {
			current, err := termUsage(ctx, q, org, usage)
			if err != nil {
				return err
			}
			if current.Used == current.Limit {
				refused = app.ErrQuota
				return nil
			}
		}
		// Retain the proof reservation on a business refusal. All operating
		// effects, metering and the durable receipt use a single savepoint.
		op, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		var p app.Principal
		p.Scope, p.Member, p.Actor.AccountID = req.Scope, row.OwnerID, row.AccountID
		a := &admission{tx: op, principal: p, policy: policy, clientID: key.ClientID, status: state}
		s.admitted = a
		out.JSON, refused = run(ctx, operatingPort{s}, p)
		a.tx = nil
		if refused == nil {
			if !a.called || write != audit.ValidID(a.operation) || len(out.JSON) == 0 {
				return app.ErrUnavailable
			}
			out.Usage, refused = a.consume(ctx, db.New(op), req, usage)
		}
		if refused != nil {
			return op.Rollback(ctx)
		}
		return op.Commit(ctx)
	})
	if err != nil {
		return app.MachineResult{}, err
	}
	if refused != nil {
		return app.MachineResult{}, refused
	}
	return out, nil
}

func (a *admission) consume(ctx context.Context, q *db.Queries, req app.SignedRequest, u app.Usage) (app.Usage, error) {
	org := req.Scope.OrgID().String()
	var err error
	if a.replayed {
		limited, e := q.FiscalReplayLimited(ctx, db.FiscalReplayLimitedParams{OrgID: org, ClientID: a.clientID, OperationID: a.operation})
		if e != nil {
			return app.Usage{}, e
		}
		if limited {
			return app.Usage{}, app.ErrRate
		}
		err = q.EnsureFiscalReplayTerm(ctx, db.EnsureFiscalReplayTermParams{OrgID: org, TermStart: u.TermStart, TermEnd: u.TermEnd, Plan: u.Plan})
		if err == nil {
			u, err = termUsage(ctx, q, org, u)
		}
	} else {
		u.Used, err = q.ChargeFiscalCall(ctx, db.ChargeFiscalCallParams{OrgID: org, TermStart: u.TermStart, TermEnd: u.TermEnd, Plan: u.Plan, Allowance: u.Limit})
		if errors.Is(err, pgx.ErrNoRows) {
			if v, e := termUsage(ctx, q, org, u); e == nil && v.Used == v.Limit {
				return app.Usage{}, app.ErrQuota
			}
			return app.Usage{}, app.ErrUnavailable
		}
	}
	if err != nil {
		return app.Usage{}, err
	}
	n, err := q.RecordFiscalRequest(ctx, db.RecordFiscalRequestParams{OrgID: org, ClientID: a.clientID, RequestID: req.Proof.Request, TermStart: u.TermStart, Action: req.Action, OperationID: a.operation, Charged: !a.replayed})
	if err != nil {
		return app.Usage{}, err
	}
	if n != 1 {
		return app.Usage{}, app.ErrConflict
	}
	return u, nil
}
