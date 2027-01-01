package adapters

import (
	"context"
	"strconv"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// EventAttempt is one event without a terminal stage.
type EventAttempt struct {
	OperationID, DocumentID, Model string
	Kind                           event.Kind
	Sequence, Attempt              int
	Lot                            int64
	Stage                          dispatch.State
	Revision, Checks               int
	Since                          time.Time
}

// Open lists the unresolved events of the selected company, oldest step
// first. The second result says that the list was cut.
func (w EventWorker) Open(ctx context.Context, p app.Principal) (out []EventAttempt, more bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, eventFamily); err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalOpenEvents(ctx, db.FiscalOpenEventsParams{OrgID: p.Scope.OrgID().String(), RowLimit: openLimit + 1})
		if err != nil {
			return err
		}
		more = len(rows) > openLimit
		for _, r := range rows[:min(len(rows), openLimit)] {
			out = append(out, EventAttempt{OperationID: r.OperationID, DocumentID: r.DocumentID, Model: r.Model, Kind: event.Kind(r.Kind), Sequence: int(r.Sequence),
				Attempt: int(r.Attempt), Lot: r.LotNo, Stage: dispatch.State(r.Stage), Revision: int(r.Revision), Checks: int(r.Checks), Since: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, more, nil
}

// Replies opens every sealed reply of one event and returns codes only: the
// service status, then the status of the event or of the document.
func (w EventWorker) Replies(ctx context.Context, p app.Principal, op string) (out []JournalReply, err error) {
	if !audit.ValidID(op) {
		return nil, app.ErrInvalid
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		j, err := w.read(ctx, tx, p, op)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, j.source.Request, actionInspect) != nil {
			return app.ErrLegalDenied
		}
		org := p.Scope.OrgID().String()
		rows, err := db.New(tx).FiscalEventReplies(ctx, db.FiscalEventRepliesParams{OrgID: org, OperationID: op})
		if err != nil {
			return err
		}
		for _, r := range rows {
			stage, lookup := dispatch.State(r.Stage), r.Checks > 0
			raw, err := w.Vault.Open(org, op, nfeEvidenceKind(stage), r.EvidenceBox)
			if err != nil || !j.decides(ctx, stage, lookup, raw) {
				return app.ErrUnavailable
			}
			_, soap, _ := openNFeReply(raw)
			seen, _ := nfe.ObserveEvent(j.event, uint64(j.source.Lot), lookup, soap)
			out = append(out, JournalReply{Revision: int(r.Revision), Stage: stage, Lookup: lookup, Codes: seen.Codes, At: seen.At, RecordedAt: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EventReturn names the ledger return that belongs to one registered
// cancellation or substitution.
type EventReturn struct{ CommandID, OperationID, EntryID string }

// LinkReturn records the reference between two facts that already exist
// (B-BR-FIS-221). It posts nothing: stock, revenue and cash stay as the
// ledger command left them.
func (w EventWorker) LinkReturn(ctx context.Context, p app.Principal, c EventReturn) (replay bool, err error) {
	if !audit.ValidID(c.CommandID) || !audit.ValidID(c.OperationID) || !audit.ValidID(c.EntryID) || c.CommandID == c.OperationID || c.CommandID == c.EntryID {
		return false, app.ErrInvalid
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, eventFamily); err != nil {
			return err
		}
		j, err := w.read(ctx, tx, p, c.OperationID)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, j.source.Request, actionLink) != nil {
			return app.ErrLegalDenied
		}
		if j.progress().Stage != dispatch.Matched || j.event.Kind() == event.Correct {
			return app.ErrConflict
		}
		org := p.Scope.OrgID().String()
		hash := nfeHash([]byte(eventLinkAction + ".v1:" + org + ":" + p.Member + ":" + p.Actor.AccountID + ":" + c.OperationID + ":" + c.EntryID + ":" + strconv.Itoa(j.progress().Revision)))
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, audit.Event{OperationID: c.CommandID, ActorID: p.Actor.AccountID, Action: eventLinkAction,
			TargetType: eventTarget, TargetID: c.OperationID, RequestHash: hash}, func(ctx context.Context, tx pgx.Tx) error {
			return oneRow(db.New(tx).LinkFiscalEventReturn(ctx, db.LinkFiscalEventReturnParams{OrgID: org, OperationID: c.CommandID, MemberID: p.Member, EventID: c.OperationID, EntryID: c.EntryID}))
		})
		return err
	})
	return err == nil && replay, err
}
