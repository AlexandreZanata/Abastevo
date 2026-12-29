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
	src, err := w.current(ctx, tx, p, a, in)
	if err != nil {
		return err
	}
	if src.binding(p.Scope.OrgID().String(), p.Member, p.Actor.AccountID) != j.row.RequestHash {
		return app.ErrConflict
	}
	return nil
}

func appendNFe(ctx context.Context, tx pgx.Tx, p app.Principal, j *nfeJob, stage dispatch.State, box []byte) error {
	r := &j.row
	if stage == dispatch.Rejected || !dispatch.CanAppend(dispatch.State(r.Stage), stage, int(r.Checks)) {
		return app.ErrConflict
	}
	count := r.Checks
	if stage == dispatch.Checking {
		count++
	}
	a := j.source.Approval
	at, err := db.New(tx).AppendFiscalNFeStep(ctx, db.AppendFiscalNFeStepParams{
		OrgID: p.Scope.OrgID().String(), OperationID: a.OperationID, PriorRevision: r.Revision,
		MemberID: p.Member, Stage: string(stage), Checks: count, Expiry: a.Expires, EvidenceBox: box})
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
	until := j.row.RecordedAt.Time.Add(time.Minute << j.row.Checks)
	if expiry := time.Unix(j.source.Approval.Expires, 0); action != dispatch.Lookup && expiry.Before(until) {
		return expiry
	}
	return until
}

func (w NFeWorker) intent(ctx context.Context, tx pgx.Tx, p app.Principal, j *nfeJob, action dispatch.Action) error {
	if err := w.authorize(ctx, tx, p, *j, action); err != nil {
		return err
	}
	switch action {
	case dispatch.Wait, dispatch.Stop:
		return nil
	case dispatch.Escalate:
		return appendNFe(ctx, tx, p, j, dispatch.Review, nil)
	case dispatch.Sign:
		if w.Sign == nil {
			return app.ErrLegalDenied
		}
		return appendNFe(ctx, tx, p, j, dispatch.Signing, nil)
	case dispatch.Lookup:
		if w.Lookup == nil {
			return app.ErrUnavailable
		}
		return appendNFe(ctx, tx, p, j, dispatch.Checking, nil)
	case dispatch.Submit:
		if w.Submit == nil {
			return app.ErrUnavailable
		}
		return appendNFe(ctx, tx, p, j, dispatch.Sending, nil)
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
	}
	return dispatch.Uncertain, nil, nil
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
		if stage == dispatch.Matched && !validNFeReceipt(ctx, actual.batch, actual.row.Checks > 0, raw) {
			return app.ErrUnavailable
		}
	}
	var box []byte
	if stage == dispatch.Matched || stage == dispatch.Signed {
		box, err = w.Vault.Seal(org, op, string(stage), raw)
		if err != nil {
			return app.ErrUnavailable
		}
	}
	return appendNFe(ctx, tx, p, j, stage, box)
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
