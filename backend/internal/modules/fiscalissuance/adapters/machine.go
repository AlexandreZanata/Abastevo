package adapters

import (
	"context"
	"errors"
	"strings"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// Each admission belongs only to the copy of Store passed to one
// invocation. Keep ordinary workspace methods on the caller's transaction.
type admission struct {
	tx                          pgx.Tx
	principal                   app.Principal
	policy                      access.Policy
	clientID, operation         string
	scopes                      []string
	reach                       site.Reach
	status                      app.Status
	called, replayed, exhausted bool
	// free marks a status read: it spends no unit and changes nothing.
	free bool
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
	write, free := strings.HasSuffix(scope, ".write"), req.Action == client.StatusAction
	policy := app.Policy(write)
	if strings.HasPrefix(scope, "cash.") || strings.HasPrefix(scope, "schedule.") {
		policy = app.CashPolicy(write)
	}
	var out app.MachineResult
	var refused error
	var quota app.QuotaRefusal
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
		if !client.Allowed(row.Scopes, req.Action) {
			return app.ErrForbidden
		}
		if err = s.Authority.CheckMandateTx(ctx, tx, req.Scope, row.AccountID, row.OwnerID, policy); err != nil {
			return err
		}
		// The immutable grant may have expired or been revoked while acquiring
		// the organization lock. A later OWNER assignment is a different mandate.
		confirmed, err := q.ConfirmFiscalMandate(ctx, db.ConfirmFiscalMandateParams{
			OrgID: org, ClientID: key.ClientID, OwnerID: row.OwnerID, AccountID: row.AccountID,
			AssignmentID: row.AssignmentID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if !confirmed.ActiveOwner {
			return app.ErrForbidden
		}
		now := confirmed.Epoch
		if !req.Proof.Current(now) {
			return app.ErrUnauthorized
		}
		state, err := s.Billing.StatusTx(ctx, tx, req.Scope)
		if err != nil {
			return err
		}
		usage := allowance(state)
		if !usage.Enabled || now < usage.TermStart || now >= usage.AccessEnd {
			return app.ErrForbidden
		}
		if err = q.ExpireFiscalAttempts(ctx, org); err != nil {
			return err
		}
		reserved, err := q.ReserveFiscalAttempt(ctx, db.ReserveFiscalAttemptParams{
			OrgID: org, ClientID: key.ClientID, RequestID: req.Proof.Request,
			TermStart: usage.TermStart, TermEnd: usage.TermEnd, Plan: usage.Plan,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrConflict
		}
		if err != nil || !reserved.Matched || reserved.Used < 0 || reserved.Used > usage.Limit {
			return app.ErrUnavailable
		}
		meter := db.RecordFiscalOutcomeParams{
			OrgID: org, TermStart: usage.TermStart, TermEnd: usage.TermEnd, Plan: usage.Plan,
			// A term opened only by its grace still observes inside itself.
			Allowance: usage.Limit, ObservedFrom: min(now, usage.TermEnd-1),
		}
		// The key may stop working within this second, so it is never late.
		keyEnd := row.ExpiresAt.Time.Unix()
		quota = app.QuotaRefusal{Usage: usage, Now: now, KeyEnd: keyEnd}
		quota.Usage.Used = usage.Limit
		// A write still needs the audit lookup for receipt recovery. Reads
		// can stop here without opening a savepoint or reading the ledger.
		exhausted := reserved.Used == usage.Limit
		if exhausted && !write && !free {
			refused = app.ErrQuota
			return countRefusal(ctx, q, meter, refused)
		}
		// Retain the proof reservation on a business refusal. All operating
		// effects, metering and the durable receipt use a single savepoint.
		op, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		var p app.Principal
		p.Scope, p.Member, p.Actor.AccountID = req.Scope, row.OwnerID, row.AccountID
		a := &admission{tx: op, principal: p, policy: policy, clientID: key.ClientID, scopes: row.Scopes, reach: site.Reach{Default: len(row.EstablishmentIds) == 0, IDs: row.EstablishmentIds}, status: state, exhausted: exhausted, free: free}
		s.admitted = a
		out.JSON, refused = run(ctx, operatingPort{s}, p)
		a.tx = nil
		if errors.Is(refused, app.ErrBusy) {
			// Nothing ran. Release the proof with everything else, so
			// that the same signed request may be sent again.
			return refused
		}
		if refused == nil {
			if !a.called || write != audit.ValidID(a.operation) || len(out.JSON) == 0 {
				return app.ErrUnavailable
			}
			out.Usage, out.KeyEnd = usage, keyEnd
			out.Usage.Used, refused = a.consume(ctx, db.New(op), req, meter)
			if refused != nil && !errors.Is(refused, app.ErrRate) && !errors.Is(refused, app.ErrQuota) {
				// A failed meter or receipt is an outer failure. Never
				// turn it into an apparently committed business refusal.
				return refused
			}
		}
		if refused != nil {
			if err := op.Rollback(ctx); err != nil {
				return err
			}
			return countRefusal(ctx, q, meter, refused)
		}
		return op.Commit(ctx)
	})
	if err != nil {
		return app.MachineResult{}, err
	}
	if errors.Is(refused, app.ErrQuota) {
		return app.MachineResult{}, quota
	}
	if refused != nil {
		return app.MachineResult{}, refused
	}
	return out, nil
}

func countRefusal(ctx context.Context, q *db.Queries, meter db.RecordFiscalOutcomeParams, reason error) error {
	switch {
	case errors.Is(reason, app.ErrRate):
		meter.Outcome = "rate"
	case errors.Is(reason, app.ErrQuota):
		meter.Outcome = "quota"
	default:
		meter.Outcome = "refused"
	}
	_, err := q.RecordFiscalOutcome(ctx, meter)
	if err != nil {
		return app.ErrUnavailable
	}
	return nil
}

func limitFree(ctx context.Context, q *db.Queries, key db.FiscalReplayLimitedParams) error {
	limited, err := q.FiscalReplayLimited(ctx, key)
	if err != nil {
		return err
	}
	if limited {
		return app.ErrRate
	}
	return nil
}

func (a *admission) consume(ctx context.Context, q *db.Queries, req app.SignedRequest, meter db.RecordFiscalOutcomeParams) (int64, error) {
	meter.Outcome = "charged"
	if a.replayed {
		if err := limitFree(ctx, q, db.FiscalReplayLimitedParams{OrgID: meter.OrgID, ClientID: a.clientID, OperationID: a.operation}); err != nil {
			return 0, err
		}
		meter.Outcome = "replay"
	} else if a.free {
		meter.Outcome = "replay"
	}
	used, err := q.RecordFiscalOutcome(ctx, meter)
	if errors.Is(err, pgx.ErrNoRows) && !a.replayed && !a.free {
		// A competing read took the last unit. The refusal upsert
		// rechecks plan and term and fails closed on any mismatch.
		return 0, app.ErrQuota
	}
	if err != nil {
		return 0, app.ErrUnavailable
	}
	if a.free {
		// Status reads share the organization lock. The meter row that was
		// just written puts them in order before the limit is counted.
		if err := limitFree(ctx, q, db.FiscalReplayLimitedParams{OrgID: meter.OrgID, ClientID: a.clientID, OperationID: zeroUUID}); err != nil {
			return 0, err
		}
	}
	n, err := q.RecordFiscalRequest(ctx, db.RecordFiscalRequestParams{
		OrgID: meter.OrgID, ClientID: a.clientID, RequestID: req.Proof.Request, TermStart: meter.TermStart,
		Action: req.Action, OperationID: a.operation, Charged: !a.replayed && !a.free,
	})
	if err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, app.ErrConflict
	}
	return used, nil
}
