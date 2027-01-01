package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
)

const (
	eventTarget        = "fiscal.event"
	eventReserveAction = eventTarget + ".reserved"
	eventLinkAction    = eventTarget + ".return_linked"
	eventFamily        = "EVENT"
)

// EventDefinitions belongs to the private operator catalog only.
func EventDefinitions() []audit.Definition {
	return append(commandDefinitions(eventTarget),
		audit.Definition{Action: eventReserveAction, TargetType: eventTarget},
		audit.Definition{Action: eventLinkAction, TargetType: eventTarget})
}

// EventWorker records cancellation, correction letter and substitution of a
// document that NFeWorker already matched (B-BR-FIS-215 to 221). The serving
// application never installs it. While the official event schemas are absent
// every method refuses, unless a database test opens the synthetic gate.
type EventWorker struct {
	privateEvent
	Store Store
	// Documents only reads the authorized original.
	Documents NFeWorker
	Vault     *dpsvault.EventVault
	Gate      nfe.EventGate
	// Authorize and Facts perform local checks only.
	Authorize func(context.Context, pgx.Tx, app.Principal, EventApproval, EventRequest, string) error
	Facts     func(context.Context, pgx.Tx, app.Principal, EventApproval, EventRequest) (EventFacts, error)
	Policy    nfe.EventPolicy
	LeafDER   []byte
	Sign      func(context.Context, event.Event, []byte) ([]byte, error)
	Submit    func(context.Context, []byte) ([]byte, error)
	// Lookup consults the document, never the event. It may return a
	// correlated reply together with an error, as in NFeWorker.
	Lookup func(context.Context, string, string) ([]byte, [32]byte, error)
}

// Additional actions for the Authorize port of an event.
const (
	actionPreview = "PREVIEW"
	actionLink    = "LINK_RETURN"
)

func (w EventWorker) scoped(ctx context.Context, p app.Principal, work func(pgx.Tx) error) error {
	if !w.Gate.Open() || w.Store.admitted != nil || w.Vault == nil || w.Authorize == nil || !nfe.EventPolicyPresent(w.Policy) || orgapi.InPilot(ctx) {
		return app.ErrLegalDenied
	}
	return journalError(w.Store.transaction(ctx, p, app.Policy(true), work))
}

// eventChain is the position that a new event would take (B-BR-FIS-218).
type eventChain struct {
	last         string // The latest registered letter.
	lastSequence int
	prior        string
	attempt      int
}

// chainOf reads the events of one document without the attempt under review.
// The rows come in chain order.
func chainOf(rows []db.FiscalDocumentEventsRow, own string, r EventRequest, supersedes string) (eventChain, error) {
	letter := r.Kind == event.Correct
	c := eventChain{attempt: 1}
	refused := ""
	for _, row := range rows {
		if row.OperationID == own {
			continue
		}
		stage, end := dispatch.State(row.Stage), row.Slot == "END"
		// A registered or unresolved end closes the document to new events.
		// An unresolved letter closes only the letters: the term of a
		// cancellation is too short to wait for it.
		if end && stage != dispatch.Rejected && stage != dispatch.Abandoned || !end && letter && !stage.Closed() {
			return eventChain{}, app.ErrConflict
		}
		if end == letter {
			continue
		}
		c.prior, refused = row.OperationID, row.OperationID
		if c.attempt = int(row.Attempt) + 1; stage == dispatch.Matched {
			c.last, c.lastSequence, c.attempt, refused = row.OperationID, int(row.Sequence), 1, ""
		}
	}
	if refused != supersedes || r.Sequence != c.lastSequence+1 {
		return eventChain{}, app.ErrConflict
	}
	return c, nil
}

type eventDecision struct {
	source eventSource
	event  event.Event
	chain  eventChain
	issuer string
}

// decide judges the event from the stored original, the other events of the
// document and the reviewed facts, all at the database clock. own names the
// attempt that already exists, if any.
func (w EventWorker) decide(ctx context.Context, tx pgx.Tx, p app.Principal, a EventApproval, r EventRequest, own string) (eventDecision, error) {
	if err := primaryOnly(ctx, tx, eventFamily); err != nil {
		return eventDecision{}, err
	}
	status, err := w.Store.status(ctx, tx, p)
	if err != nil {
		return eventDecision{}, app.ErrUnavailable
	}
	if !status.CanWrite || w.Facts == nil || w.Documents.Vault == nil || w.Documents.Authorize == nil || !nfe.BatchPolicyPresent(w.Documents.Policy) {
		return eventDecision{}, app.ErrLegalDenied
	}
	org := p.Scope.OrgID().String()
	doc, err := w.Documents.read(ctx, tx, p, a.DocumentID)
	if err != nil {
		return eventDecision{}, err
	}
	if w.Documents.Authorize(ctx, tx, p, doc.source.Approval, doc.source.Input, actionInspect) != nil {
		return eventDecision{}, app.ErrLegalDenied
	}
	if doc.progress().Stage != dispatch.Matched {
		return eventDecision{}, app.ErrConflict
	}
	if err := w.Store.issuedBy(ctx, tx, p, doc.source.Input.DraftID, doc.source.Input.EstablishmentID); err != nil {
		return eventDecision{}, err
	}
	protocol, digest, err := doc.authorization(ctx)
	if err != nil {
		return eventDecision{}, app.ErrUnavailable
	}
	rows, err := db.New(tx).FiscalDocumentEvents(ctx, db.FiscalDocumentEventsParams{OrgID: org, DocumentID: a.DocumentID})
	if err != nil {
		return eventDecision{}, err
	}
	chain, err := chainOf(rows, own, r, a.Supersedes)
	if err != nil {
		return eventDecision{}, err
	}
	var corrected []string
	if chain.last != "" {
		letter, err := w.load(ctx, tx, p, chain.last)
		if err != nil {
			return eventDecision{}, err
		}
		corrected = letter.event.Fields()
	}
	facts, err := w.Facts(ctx, tx, p, a, r)
	if err != nil {
		return eventDecision{}, app.ErrLegalDenied
	}
	now := doc.row.DbNow.Time
	src := eventSource{Approval: a, Request: r, Rule: facts.Rule, Substitute: facts.Substitute, Admitted: now.UTC(), Digest: digest,
		Original: event.Original{AccessKey: doc.snapshot.AccessKey(), Protocol: protocol.Number, IssuedAt: doc.snapshot.IssuedAt, AuthorizedAt: protocol.ReceivedAt,
			Authorized: event.Yes, Circulated: facts.Circulated, Receivable: facts.Receivable, Blocked: facts.Blocked, Unanswered: facts.Unanswered,
			LastSequence: chain.lastSequence, Corrected: corrected, Substance: substance(doc.snapshot)}}
	e, raw, err := src.admit(now)
	if err != nil {
		return eventDecision{}, app.ErrLegalDenied
	}
	src.XML = raw
	return eventDecision{source: src, event: e, chain: chain, issuer: doc.row.IssuerKey}, nil
}

// authorization reads the protocol of a matched document from its sealed
// evidence and the digest of its signed target.
func (j nfeJob) authorization(ctx context.Context) (nfe.Protocol, string, error) {
	scope, err := j.batch.LookupIdentity(ctx)
	if err != nil {
		return nfe.Protocol{}, "", err
	}
	if len(j.receipt) <= receiptHeader {
		return nfe.Protocol{}, "", app.ErrUnavailable
	}
	soap := j.receipt[receiptHeader : receiptHeader+int(binary.BigEndian.Uint32(j.receipt[1+sha256.Size:receiptHeader]))]
	var archive nfe.Archive55
	if j.row.Checks > 0 {
		archive, err = j.batch.MatchLookup(ctx, soap, [32]byte(j.receipt[1:1+sha256.Size]))
	} else {
		archive, err = j.batch.Match(ctx, soap)
	}
	return archive.Protocol, scope.Digest, err
}

// Preview returns the only unsigned document that the current facts admit.
// It records nothing. The approval needs no more than DocumentID and, for a
// new attempt, Supersedes.
func (w EventWorker) Preview(ctx context.Context, p app.Principal, a EventApproval, r EventRequest) (raw []byte, err error) {
	if !audit.ValidID(a.DocumentID) || a.Supersedes != "" && !audit.ValidID(a.Supersedes) {
		return nil, app.ErrInvalid
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if w.Authorize(ctx, tx, p, a, r, actionPreview) != nil {
			return app.ErrLegalDenied
		}
		d, err := w.decide(ctx, tx, p, a, r, "")
		raw = d.source.XML
		return err
	})
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// approved also requires the reviewed bytes and the reviewed signing leaf.
func (w EventWorker) approved(ctx context.Context, tx pgx.Tx, p app.Principal, a EventApproval, r EventRequest, own string) (eventDecision, error) {
	d, err := w.decide(ctx, tx, p, a, r, own)
	if err != nil {
		return eventDecision{}, err
	}
	if !a.valid(p.Actor.AccountID, d.source.Admitted) || nfeHash(d.source.XML) != a.PreviewHash || nfeHash(w.LeafDER) != a.LeafHash ||
		!nfe.CompatibleLeaf55(w.LeafDER, d.event.At()) {
		return eventDecision{}, app.ErrLegalDenied
	}
	return d, nil
}

// Reserve appends one approved event to the history of its document. The
// organization root lock serializes the chain and the lots.
func (w EventWorker) Reserve(ctx context.Context, p app.Principal, a EventApproval, r EventRequest) (bool, error) {
	if !a.identified() {
		return false, app.ErrInvalid
	}
	replay := false
	err := w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, eventFamily); err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, a, r, "RESERVE") != nil {
			return app.ErrLegalDenied
		}
		org := p.Scope.OrgID().String()
		hash := eventBinding(org, p.Member, p.Actor.AccountID, a, r)
		stored, err := w.read(ctx, tx, p, a.OperationID)
		if err == nil {
			// The reply to the first call was lost. The term may be over by
			// now, so the stored attempt answers.
			if replay = stored.row.RequestHash == hash; !replay {
				return app.ErrConflict
			}
			return nil
		}
		if !errors.Is(err, app.ErrMissing) {
			return err
		}
		d, err := w.approved(ctx, tx, p, a, r, "")
		if err != nil {
			return err
		}
		known, err := w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, audit.Event{OperationID: a.OperationID, ActorID: p.Actor.AccountID, Action: eventReserveAction,
			TargetType: eventTarget, TargetID: a.DocumentID, RequestHash: hash}, func(ctx context.Context, tx pgx.Tx) error {
			return w.claim(ctx, db.New(tx), org, p.Member, d)
		})
		if err == nil && known {
			return app.ErrUnavailable // Audited, and yet without a record.
		}
		return err
	})
	return err == nil && replay, err
}

func (w EventWorker) claim(ctx context.Context, q *db.Queries, org, member string, d eventDecision) error {
	lot, err := q.NextFiscalEventLot(ctx, db.NextFiscalEventLotParams{OrgID: org, IssuerKey: d.issuer})
	if err != nil {
		return err
	}
	s := d.source
	s.Lot = lot
	raw, err := s.privateBytes()
	if err != nil {
		return app.ErrUnavailable
	}
	box, err := w.Vault.Seal(org, s.Approval.OperationID, "UNSIGNED", raw)
	if err != nil {
		return app.ErrUnavailable
	}
	if err = oneRow(q.ReserveFiscalEvent(ctx, db.ReserveFiscalEventParams{OrgID: org, OperationID: s.Approval.OperationID, MemberID: member, DocumentID: s.Approval.DocumentID,
		Kind: string(d.event.Kind()), Sequence: int32(d.event.Sequence()), Attempt: int32(d.chain.attempt), LotNo: lot, SourceBox: box, PriorID: d.chain.prior})); err != nil {
		return err
	}
	_, err = q.BeginFiscalEvent(ctx, db.BeginFiscalEventParams{OrgID: org, OperationID: s.Approval.OperationID, MemberID: member, Expiry: s.Approval.Expires})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrLegalDenied
	}
	return err
}

type EventProgress struct {
	Stage            dispatch.State
	Revision, Checks int
}

type eventJob struct {
	privateEvent
	row    db.ReadFiscalEventRow
	source eventSource
	event  event.Event
	signed []byte
	batch  *nfe.EventBatch
}

func (j eventJob) progress() EventProgress {
	return EventProgress{Stage: dispatch.State(j.row.Stage), Revision: int(j.row.Revision), Checks: int(j.row.Checks)}
}

// load rebuilds the decision from the sealed record and compares every stored
// column with it. A recovery login can do this without the invoice journal.
func (w EventWorker) load(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (eventJob, error) {
	org := p.Scope.OrgID().String()
	r, err := db.New(tx).ReadFiscalEvent(ctx, db.ReadFiscalEventParams{OrgID: org, OperationID: op})
	if errors.Is(err, pgx.ErrNoRows) {
		return eventJob{}, app.ErrMissing
	}
	if err != nil || !r.RecordedAt.Valid || !r.DbNow.Valid {
		return eventJob{}, app.ErrUnavailable
	}
	raw, err := w.Vault.Open(org, op, "UNSIGNED", r.SourceBox)
	if err != nil {
		return eventJob{}, app.ErrUnavailable
	}
	src, err := openEventSource(raw)
	if err != nil {
		return eventJob{}, err
	}
	e, err := src.frozen()
	if err != nil {
		return eventJob{}, err
	}
	a := src.Approval
	if a.OperationID != op || a.DocumentID != r.DocumentID || src.Lot != r.LotNo || string(e.Kind()) != r.Kind || e.Sequence() != int(r.Sequence) ||
		e.Key().Model != r.Model || nfeIssuer(e.Key().Model, e.Key().Issuer) != r.IssuerKey || a.Supersedes != "" && a.Supersedes != r.PriorID ||
		(a.Supersedes != "") != (r.Attempt > 1) || eventBinding(org, r.MemberID, r.ActorID, a, src.Request) != r.RequestHash {
		return eventJob{}, app.ErrUnavailable
	}
	return eventJob{row: r, source: src, event: e}, nil
}

func (w EventWorker) read(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (eventJob, error) {
	j, err := w.load(ctx, tx, p, op)
	if err != nil {
		return eventJob{}, err
	}
	org, r := p.Scope.OrgID().String(), j.row
	stage := j.progress().Stage
	switch stage {
	case dispatch.Abandoned:
		return j, nil
	case dispatch.Reserved, dispatch.Signing:
		if len(r.SignedBox) != 0 {
			return eventJob{}, app.ErrUnavailable
		}
		return j, nil
	case dispatch.Signed, dispatch.Sending, dispatch.Checking, dispatch.Uncertain, dispatch.Matched, dispatch.Rejected, dispatch.Review:
	default:
		return eventJob{}, app.ErrUnavailable
	}
	if j.signed, err = w.Vault.Open(org, op, "SIGNED", r.SignedBox); err != nil {
		return eventJob{}, app.ErrUnavailable
	}
	if j.batch, err = w.checked(ctx, j, j.signed); err != nil {
		return eventJob{}, app.ErrUnavailable
	}
	kind := nfeEvidenceKind(stage)
	if kind == "" || stage == dispatch.Uncertain && len(r.EvidenceBox) == 0 {
		return j, nil
	}
	raw, err := w.Vault.Open(org, op, kind, r.EvidenceBox)
	if err != nil || !j.proves(ctx, stage, raw) {
		return eventJob{}, app.ErrUnavailable
	}
	return j, nil
}

// checked pins the signing leaf of the approval across rotations.
func (w EventWorker) checked(ctx context.Context, j eventJob, signed []byte) (*nfe.EventBatch, error) {
	pin, err := hex.DecodeString(j.source.Approval.LeafHash)
	if err != nil || len(pin) != sha256.Size {
		return nil, app.ErrUnavailable
	}
	return nfe.NewEventBatch(ctx, w.Gate, j.event, uint64(j.source.Lot), signed, sha256.Sum256(signed), [32]byte(pin), w.Policy)
}

// closes is the end of the reviewed term, counted as Admit counts it.
func (s eventSource) closes() time.Time { return s.Original.AuthorizedAt.Add(s.Rule.Window) }
