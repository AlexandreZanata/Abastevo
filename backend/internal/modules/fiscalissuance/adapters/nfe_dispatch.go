package adapters

import (
	"bytes"
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (w NFeWorker) authorize(ctx context.Context, tx pgx.Tx, p app.Principal, j nfeJob, action dispatch.Action) error {
	a, in := j.source.Approval, j.source.Input
	if w.Authorize(ctx, tx, p, a, in, string(action)) != nil {
		return app.ErrLegalDenied
	}
	if action != dispatch.Sign && action != dispatch.Submit {
		return nil
	}
	if p.Actor.AccountID != j.row.ActorID || p.Member != j.row.MemberID {
		return app.ErrLegalDenied
	}
	src, err := w.current(ctx, tx, p, a, in, j.source.Consumer)
	if err != nil {
		return err
	}
	if src.binding(p.Scope.OrgID().String(), p.Member, p.Actor.AccountID) != j.row.RequestHash {
		return app.ErrConflict
	}
	return nil
}

// command names the audit event of an operator decision, or is empty.
func appendNFe(ctx context.Context, tx pgx.Tx, p app.Principal, j *nfeJob, stage dispatch.State, box []byte, command string) error {
	r := &j.row
	if !dispatch.CanAppend(dispatch.State(r.Stage), stage, int(r.Checks)) || dispatch.State(r.Stage) == dispatch.Review && command == "" {
		return app.ErrConflict
	}
	count := r.Checks
	if stage == dispatch.Checking {
		count++
	}
	var at pgtype.Timestamptz
	var err error
	a, org := j.source.Approval, p.Scope.OrgID().String()
	if command == "" {
		at, err = db.New(tx).AppendFiscalNFeStep(ctx, db.AppendFiscalNFeStepParams{OrgID: org, OperationID: a.OperationID, PriorRevision: r.Revision,
			MemberID: p.Member, Stage: string(stage), Checks: count, Expiry: a.Expires, EvidenceBox: box})
	} else {
		at, err = db.New(tx).CommandFiscalNFeStep(ctx, db.CommandFiscalNFeStepParams{OrgID: org, OperationID: a.OperationID, PriorRevision: r.Revision,
			MemberID: p.Member, Stage: string(stage), Checks: count, CommandID: command})
	}
	if err != nil {
		return err
	}
	if !at.Valid {
		return app.ErrUnavailable
	}
	r.Stage, r.Checks, r.RecordedAt = string(stage), count, at
	r.Revision++
	return nil
}

func (j nfeJob) deadline(action dispatch.Action) time.Time {
	until := j.row.RecordedAt.Time.Add(dispatch.Delay(int(j.row.Checks)))
	if expiry := time.Unix(j.source.Approval.Expires, 0); action != dispatch.Lookup && expiry.Before(until) {
		return expiry
	}
	return until
}

func (w NFeWorker) intent(ctx context.Context, tx pgx.Tx, p app.Principal, j *nfeJob, action dispatch.Action) error {
	if w.lookupOnly && !dispatch.State(j.row.Stage).Sent() {
		return app.ErrLegalDenied
	}
	if err := w.authorize(ctx, tx, p, *j, action); err != nil {
		return err
	}
	switch action {
	case dispatch.Wait, dispatch.Stop:
		return nil
	case dispatch.Escalate:
		return appendNFe(ctx, tx, p, j, dispatch.Review, nil, "")
	case dispatch.Sign:
		if w.Sign == nil {
			return app.ErrLegalDenied
		}
		return appendNFe(ctx, tx, p, j, dispatch.Signing, nil, "")
	case dispatch.Lookup:
		if w.Lookup == nil {
			return app.ErrUnavailable
		}
		return appendNFe(ctx, tx, p, j, dispatch.Checking, nil, "")
	case dispatch.Submit:
		if w.Submit == nil {
			return app.ErrUnavailable
		}
		return appendNFe(ctx, tx, p, j, dispatch.Sending, nil, "")
	}
	return app.ErrUnavailable
}

// execute runs outside database transactions. Lookup receives only the
// original identity. Neither errors nor unexpected replies can reach Submit.
func (w NFeWorker) execute(ctx context.Context, j nfeJob, action dispatch.Action) (dispatch.State, []byte, error) {
	if ctx.Err() != nil {
		return "", nil, app.ErrUnavailable
	}
	var soap []byte
	var pin [32]byte
	var err error
	switch action {
	case dispatch.Sign:
		signed, e := w.Sign(ctx, j.snapshot, bytes.Clone(j.source.XML))
		if e != nil || len(signed) == 0 || len(signed) > 16<<10 {
			return "", nil, app.ErrUnavailable
		}
		return dispatch.Signed, bytes.Clone(signed), nil
	case dispatch.Submit:
		body, e := j.batch.Prepare(ctx)
		if e != nil || ctx.Err() != nil {
			return "", nil, app.ErrUnavailable
		}
		soap, err = w.Submit(ctx, body)
	case dispatch.Lookup:
		s, e := j.batch.LookupIdentity(ctx)
		if e != nil || ctx.Err() != nil {
			return "", nil, app.ErrUnavailable
		}
		soap, pin, err = w.Lookup(ctx, s.AccessKey, s.Digest)
	default:
		return "", nil, app.ErrUnavailable
	}
	if err == nil && ctx.Err() == nil {
		if receipt := nfeReceipt(ctx, j.batch, action == dispatch.Lookup, pin, soap); receipt != nil {
			return dispatch.Matched, receipt, nil
		}
		if action == dispatch.Submit {
			if refusal := nfeRefusal(ctx, j.batch, soap); refusal != nil {
				return dispatch.Rejected, refusal, nil
			}
		}
	}
	// Whatever is left decides nothing. Keep it only if it answers this
	// identity and operation. An error never upgrades the reply.
	return dispatch.Uncertain, nfeObservation(j.snapshot.AccessKey(), action == dispatch.Lookup, pin, soap), nil
}

// finish fences delayed completions by revision and reauthorizes the exact
// frozen attempt. No public status or ledger row is updated by this method.
func (w NFeWorker) finish(ctx context.Context, tx pgx.Tx, p app.Principal, j *nfeJob, stage dispatch.State, raw []byte) error {
	org, op := p.Scope.OrgID().String(), j.source.Approval.OperationID
	actual, err := w.read(ctx, tx, p, op)
	if err != nil {
		return err
	}
	if actual.progress() != j.progress() || actual.row.RequestHash != j.row.RequestHash || !bytes.Equal(actual.signed, j.signed) {
		return app.ErrConflict
	}
	if stage == dispatch.Signed {
		if actual.row.DbNow.Time.Sub(actual.row.RecordedAt.Time) >= time.Minute {
			return app.ErrConflict
		}
		if err = w.authorize(ctx, tx, p, actual, dispatch.Sign); err != nil {
			return err
		}
		if _, err = w.checkedBatch(ctx, actual, raw); err != nil {
			return app.ErrUnavailable
		}
	} else {
		if w.Authorize(ctx, tx, p, actual.source.Approval, actual.source.Input, "OBSERVE") != nil {
			return app.ErrLegalDenied
		}
		if (stage != dispatch.Uncertain || len(raw) > 0) && !validNFeEvidence(ctx, actual, stage, raw) {
			return app.ErrUnavailable
		}
	}
	var box []byte
	if len(raw) > 0 {
		kind := nfeEvidenceKind(stage)
		if stage == dispatch.Signed {
			kind = "SIGNED"
		}
		box, err = w.Vault.ForModel(j.row.Model).Seal(org, op, kind, raw)
		if err != nil {
			return app.ErrUnavailable
		}
	}
	return appendNFe(ctx, tx, p, j, stage, box, "")
}

// Advance commits one intent before any external action. A crash after
// SENDING, including before any bytes leave the host, consumes that intent.
// Future workers can only check the same key or escalate for review.
func (w NFeWorker) Advance(ctx context.Context, p app.Principal, op string) (NFeProgress, error) {
	if !audit.ValidID(op) {
		return NFeProgress{}, app.ErrInvalid
	}
	var j nfeJob
	var action dispatch.Action
	err := w.scoped(ctx, p, func(tx pgx.Tx) error {
		var e error
		j, e = w.read(ctx, tx, p, op)
		if e != nil {
			return e
		}
		r := j.row
		action, e = dispatch.Next(dispatch.State(r.Stage), int(r.Checks), r.RecordedAt.Time, r.DbNow.Time)
		if e != nil {
			return app.ErrUnavailable
		}
		return w.intent(ctx, tx, p, &j, action)
	})
	if err != nil {
		return NFeProgress{}, err
	}
	switch action {
	case dispatch.Wait, dispatch.Stop, dispatch.Escalate:
		return j.progress(), nil
	}
	return w.perform(ctx, p, j, action)
}

// Abandon ends an attempt that was never sent (B-BR-FIS-120). A concurrent
// send competes for the same revision, so only one of them can commit.
func (w NFeWorker) Abandon(ctx context.Context, p app.Principal, c JournalCommand) (NFeProgress, error) {
	if !c.valid(abandonReasons) {
		return NFeProgress{}, app.ErrInvalid
	}
	j, _, err := w.command(ctx, p, c, "abandoned", actionAbandon, w.load, dispatch.Abandoned)
	return j.progress(), err
}

// Reopen commits one more lookup of a reviewed attempt, then performs it.
// A replayed command performs nothing (B-BR-FIS-122).
func (w NFeWorker) Reopen(ctx context.Context, p app.Principal, c JournalCommand) (NFeProgress, error) {
	if !c.valid(reopenReasons) {
		return NFeProgress{}, app.ErrInvalid
	}
	if w.Lookup == nil {
		return NFeProgress{}, app.ErrUnavailable
	}
	j, replay, err := w.command(ctx, p, c, "reopened", actionReopen, w.read, dispatch.Checking)
	if err != nil || replay {
		return j.progress(), err
	}
	return w.perform(ctx, p, j, dispatch.Lookup)
}

func (w NFeWorker) command(ctx context.Context, p app.Principal, c JournalCommand, verb, action string,
	read func(context.Context, pgx.Tx, app.Principal, string) (nfeJob, error), to dispatch.State) (j nfeJob, replay bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "NFE"); err != nil {
			return err
		}
		if j, err = read(ctx, tx, p, c.OperationID); err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, j.source.Input, action) != nil {
			return app.ErrLegalDenied
		}
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, c.event(p, nfeTarget, verb), func(ctx context.Context, tx pgx.Tx) error {
			if j.progress().Revision != c.Revision {
				return app.ErrConflict
			}
			return appendNFe(ctx, tx, p, &j, to, nil, c.CommandID)
		})
		return err
	})
	if err != nil {
		return nfeJob{}, false, err
	}
	return j, replay, nil
}

// perform runs one committed intent and records its observation.
func (w NFeWorker) perform(ctx context.Context, p app.Principal, j nfeJob, action dispatch.Action) (NFeProgress, error) {
	work, cancel := context.WithDeadline(ctx, j.deadline(action))
	defer cancel()
	stage, raw, err := w.execute(work, j, action)
	if err != nil {
		return NFeProgress{}, err
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error { return w.finish(ctx, tx, p, &j, stage, raw) })
	if err != nil {
		return NFeProgress{}, err
	}
	return j.progress(), nil
}
