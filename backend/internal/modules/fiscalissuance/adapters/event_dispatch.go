package adapters

import (
	"bytes"
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxSignedEvent = 16 << 10

// authorize repeats the whole decision before a signature and before the one
// submission (B-BR-FIS-217). A lookup needs only its own current grant.
func (w EventWorker) authorize(ctx context.Context, tx pgx.Tx, p app.Principal, j eventJob, action dispatch.Action) error {
	a, r := j.source.Approval, j.source.Request
	if w.Authorize(ctx, tx, p, a, r, string(action)) != nil {
		return app.ErrLegalDenied
	}
	if action != dispatch.Sign && action != dispatch.Submit {
		return nil
	}
	if p.Actor.AccountID != j.row.ActorID || p.Member != j.row.MemberID {
		return app.ErrLegalDenied
	}
	_, err := w.approved(ctx, tx, p, a, r, a.OperationID)
	return err
}

// append names the audit event of an operator decision in command, if any.
func (j *eventJob) append(ctx context.Context, tx pgx.Tx, p app.Principal, stage dispatch.State, box []byte, command string) error {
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
		at, err = db.New(tx).AppendFiscalEventStep(ctx, db.AppendFiscalEventStepParams{OrgID: org, OperationID: a.OperationID, PriorRevision: r.Revision,
			MemberID: p.Member, Stage: string(stage), Checks: count, Expiry: a.Expires, EvidenceBox: box})
	} else {
		at, err = db.New(tx).CommandFiscalEventStep(ctx, db.CommandFiscalEventStepParams{OrgID: org, OperationID: a.OperationID, PriorRevision: r.Revision,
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

// deadline also ends a submission with the reviewed term.
func (j eventJob) deadline(action dispatch.Action) time.Time {
	until := j.row.RecordedAt.Time.Add(dispatch.Delay(int(j.row.Checks)))
	if action == dispatch.Lookup {
		return until
	}
	for _, limit := range []time.Time{time.Unix(j.source.Approval.Expires, 0), j.source.closes()} {
		if limit.Before(until) {
			until = limit
		}
	}
	return until
}

func (w EventWorker) intent(ctx context.Context, tx pgx.Tx, p app.Principal, j *eventJob, action dispatch.Action) error {
	if err := w.authorize(ctx, tx, p, *j, action); err != nil {
		return err
	}
	switch action {
	case dispatch.Wait, dispatch.Stop:
		return nil
	case dispatch.Escalate:
		return j.append(ctx, tx, p, dispatch.Review, nil, "")
	case dispatch.Sign:
		if w.Sign == nil {
			return app.ErrLegalDenied
		}
		return j.append(ctx, tx, p, dispatch.Signing, nil, "")
	case dispatch.Lookup:
		if w.Lookup == nil {
			return app.ErrUnavailable
		}
		return j.append(ctx, tx, p, dispatch.Checking, nil, "")
	case dispatch.Submit:
		if w.Submit == nil {
			return app.ErrUnavailable
		}
		return j.append(ctx, tx, p, dispatch.Sending, nil, "")
	}
	return app.ErrUnavailable
}

// execute runs outside database transactions. Only the committed SENDING
// intent reaches Submit, and no reply or error can reach it again.
func (w EventWorker) execute(ctx context.Context, j eventJob, action dispatch.Action) (dispatch.State, []byte, error) {
	if ctx.Err() != nil {
		return "", nil, app.ErrUnavailable
	}
	var soap []byte
	var pin [32]byte
	var err error
	lookup := action == dispatch.Lookup
	switch action {
	case dispatch.Sign:
		signed, e := w.Sign(ctx, j.event, bytes.Clone(j.source.XML))
		if e != nil || len(signed) == 0 || len(signed) > maxSignedEvent {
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
		soap, pin, err = w.Lookup(ctx, j.event.Key().Text, j.source.Digest)
	default:
		return "", nil, app.ErrUnavailable
	}
	if lookup == (pin == [32]byte{}) {
		return dispatch.Uncertain, nil, nil // A reply without its route proves nothing.
	}
	raw := nfeReply(pin, soap)
	// The document consultation reports a cancelled invoice as an error, so
	// the lookup client may return the correlated bytes beside one. An error
	// of a submission never upgrades its reply.
	if ctx.Err() == nil && (err == nil || lookup) {
		for _, stage := range []dispatch.State{dispatch.Matched, dispatch.Rejected} {
			if j.decides(ctx, stage, lookup, raw) {
				return stage, raw, nil
			}
		}
	}
	if !j.decides(ctx, dispatch.Uncertain, lookup, raw) {
		raw = nil
	}
	return dispatch.Uncertain, raw, nil
}

// decides applies the outcome table of B-BR-FIS-219 to one sealed reply.
func (j eventJob) decides(ctx context.Context, stage dispatch.State, lookup bool, raw []byte) bool {
	pin, soap, ok := openNFeReply(raw)
	if !ok || lookup == (pin == [32]byte{}) {
		return false
	}
	var err error
	switch stage {
	case dispatch.Matched:
		if lookup {
			_, err = j.batch.MatchLookup(ctx, soap, pin)
		} else {
			_, err = j.batch.Match(ctx, soap)
		}
		return err == nil
	case dispatch.Rejected:
		if lookup {
			return false
		}
		_, err = j.batch.Refused(ctx, soap)
		return err == nil
	case dispatch.Uncertain:
		_, ok = nfe.ObserveEvent(j.event, uint64(j.source.Lot), lookup, soap)
		return ok
	}
	return false
}

// proves judges the latest stored reply on the route of its own step.
func (j eventJob) proves(ctx context.Context, stage dispatch.State, raw []byte) bool {
	return j.decides(ctx, stage, j.row.Checks > 0, raw)
}

// finish fences a delayed completion by revision and by the frozen attempt.
// It changes no invoice, sale or balance.
func (w EventWorker) finish(ctx context.Context, tx pgx.Tx, p app.Principal, j *eventJob, stage dispatch.State, raw []byte) error {
	org, op := p.Scope.OrgID().String(), j.source.Approval.OperationID
	actual, err := w.read(ctx, tx, p, op)
	if err != nil {
		return err
	}
	if actual.progress() != j.progress() || actual.row.RequestHash != j.row.RequestHash || !bytes.Equal(actual.signed, j.signed) {
		return app.ErrConflict
	}
	kind := nfeEvidenceKind(stage)
	if stage == dispatch.Signed {
		kind = "SIGNED"
		if actual.row.DbNow.Time.Sub(actual.row.RecordedAt.Time) >= time.Minute {
			return app.ErrConflict
		}
		if err = w.authorize(ctx, tx, p, actual, dispatch.Sign); err != nil {
			return err
		}
		if _, err = w.checked(ctx, actual, raw); err != nil {
			return app.ErrUnavailable
		}
	} else {
		if w.Authorize(ctx, tx, p, actual.source.Approval, actual.source.Request, "OBSERVE") != nil {
			return app.ErrLegalDenied
		}
		if (stage != dispatch.Uncertain || len(raw) > 0) && !actual.proves(ctx, stage, raw) {
			return app.ErrUnavailable
		}
	}
	var box []byte
	if len(raw) > 0 {
		if box, err = w.Vault.Seal(org, op, kind, raw); err != nil {
			return app.ErrUnavailable
		}
	}
	return j.append(ctx, tx, p, stage, box, "")
}

// Advance commits one intent before any external action. A crash after
// SENDING consumes the only submission, even when no byte left the host.
func (w EventWorker) Advance(ctx context.Context, p app.Principal, op string) (EventProgress, error) {
	if !audit.ValidID(op) {
		return EventProgress{}, app.ErrInvalid
	}
	var j eventJob
	var action dispatch.Action
	err := w.scoped(ctx, p, func(tx pgx.Tx) (err error) {
		if j, err = w.read(ctx, tx, p, op); err != nil {
			return err
		}
		r := j.row
		if action, err = dispatch.Next(dispatch.State(r.Stage), int(r.Checks), r.RecordedAt.Time, r.DbNow.Time); err != nil {
			return app.ErrUnavailable
		}
		return w.intent(ctx, tx, p, &j, action)
	})
	if err != nil {
		return EventProgress{}, err
	}
	switch action {
	case dispatch.Wait, dispatch.Stop, dispatch.Escalate:
		return j.progress(), nil
	}
	return w.perform(ctx, p, j, action)
}

// Abandon ends an event that was never sent.
func (w EventWorker) Abandon(ctx context.Context, p app.Principal, c JournalCommand) (EventProgress, error) {
	if !c.valid(abandonReasons) {
		return EventProgress{}, app.ErrInvalid
	}
	j, _, err := w.command(ctx, p, c, "abandoned", actionAbandon, w.load, dispatch.Abandoned)
	return j.progress(), err
}

// Reopen commits one more lookup of a reviewed event, then performs it. A
// replayed command performs nothing.
func (w EventWorker) Reopen(ctx context.Context, p app.Principal, c JournalCommand) (EventProgress, error) {
	if !c.valid(reopenReasons) {
		return EventProgress{}, app.ErrInvalid
	}
	if w.Lookup == nil {
		return EventProgress{}, app.ErrUnavailable
	}
	j, replay, err := w.command(ctx, p, c, "reopened", actionReopen, w.read, dispatch.Checking)
	if err != nil || replay {
		return j.progress(), err
	}
	return w.perform(ctx, p, j, dispatch.Lookup)
}

func (w EventWorker) command(ctx context.Context, p app.Principal, c JournalCommand, verb, action string,
	read func(context.Context, pgx.Tx, app.Principal, string) (eventJob, error), to dispatch.State) (j eventJob, replay bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, eventFamily); err != nil {
			return err
		}
		if j, err = read(ctx, tx, p, c.OperationID); err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, j.source.Request, action) != nil {
			return app.ErrLegalDenied
		}
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, c.event(p, eventTarget, verb), func(ctx context.Context, tx pgx.Tx) error {
			if j.progress().Revision != c.Revision {
				return app.ErrConflict
			}
			return j.append(ctx, tx, p, to, nil, c.CommandID)
		})
		return err
	})
	if err != nil {
		return eventJob{}, false, err
	}
	return j, replay, nil
}

// perform runs one committed intent and records its observation.
func (w EventWorker) perform(ctx context.Context, p app.Principal, j eventJob, action dispatch.Action) (EventProgress, error) {
	work, cancel := context.WithDeadline(ctx, j.deadline(action))
	defer cancel()
	stage, raw, err := w.execute(work, j, action)
	if err != nil {
		return EventProgress{}, err
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error { return w.finish(ctx, tx, p, &j, stage, raw) })
	if err != nil {
		return EventProgress{}, err
	}
	return j.progress(), nil
}
