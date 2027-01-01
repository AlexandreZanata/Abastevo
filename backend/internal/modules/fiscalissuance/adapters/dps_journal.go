package adapters

import (
	"bytes"
	"context"
	"crypto"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// B-BR-FIS-035 is intentionally outside the HTTP gateways. The restricted
// operator's role has its own grant and audit catalog.
const (
	dpsTarget        = "fiscal.dps"
	dpsReserveAction = dpsTarget + ".reserved"
)

func DPSDefinitions() []audit.Definition {
	return append(commandDefinitions(dpsTarget), archiveStoredDefinition, audit.Definition{Action: dpsReserveAction, TargetType: dpsTarget})
}

// DPSApproval names a separately reviewed preview and its signer. The
// policy must check this assertion using a trusted mandate, not caller data.
type DPSApproval struct {
	OperationID, ReviewerID, PreviewHash, LeafHash string
	FirstNumber, Expires                           int64
	// Supersedes names the rejected attempt that this one corrects. Omit it
	// when empty: sealed version 1 sources must keep their exact bytes.
	Supersedes string `json:",omitempty"`
}

func (a DPSApproval) valid(actor string, number int64, now time.Time) bool {
	validHash := func(h string) bool {
		b, err := hex.DecodeString(h)
		return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == h
	}
	return audit.ValidID(a.OperationID) && audit.ValidID(a.ReviewerID) && actor != a.ReviewerID &&
		(a.Supersedes == "" || audit.ValidID(a.Supersedes) && a.Supersedes != a.OperationID) &&
		a.FirstNumber > 0 && a.FirstNumber <= number && !now.IsZero() && a.Expires > now.Unix() && validHash(a.PreviewHash) && validHash(a.LeafHash)
}

// DPSAuthorization must validate the independent approval, actor, external
// series exclusivity, effective fiscal rules and mandate for the exact stage
// under the same transaction. Recovery must remain independently authorized.
type DPSAuthorization func(context.Context, pgx.Tx, app.Principal, DPSApproval, app.DPSPreviewInput, string) error

type DPSExchange interface {
	ExchangeDPS(context.Context, []byte, bool) (dispatch.State, []byte)
}

var _ DPSExchange = (*nfse.Client)(nil)

type DPSWorker struct {
	Store            Store
	Vault            *dpsvault.Vault
	Authorize        DPSAuthorization
	Signer           crypto.Signer
	LeafDER          []byte
	ApproveSignature nfse.DPSApproval
	Transport        DPSExchange
	// lookupOnly is set by Recover alone.
	lookupOnly bool
}

func (DPSWorker) String() string                 { return "[private DPS worker]" }
func (w DPSWorker) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, w.String()) }
func (w DPSWorker) LogValue() slog.Value         { return slog.StringValue(w.String()) }
func (w DPSWorker) MarshalJSON() ([]byte, error) { return json.Marshal(w.String()) }

type protectedDPS struct{}

func (protectedDPS) String() string                 { return "[private DPS record]" }
func (v protectedDPS) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v protectedDPS) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }
func (v protectedDPS) LogValue() slog.Value         { return slog.StringValue(v.String()) }

// Only encrypted inside source_box. The original clock and reviewed input
// allow deterministic reconstruction after a restart or a subsequent return.
type dpsSource struct {
	protectedDPS
	Approval  DPSApproval
	Input     app.DPSPreviewInput
	Day, CNPJ string
	Amount    int64
	XML       []byte
}

// DPSPreviewInput redacts ordinary JSON. Only this private encoder writes
// the explicit versioned fields, immediately before encryption or hashing.
func (s dpsSource) privateBytes() ([]byte, error) {
	type storedInput struct {
		app.DraftReview
		SaleID                string `json:"sale_id"`
		EntityID              string `json:"legal_entity_id"`
		EntityRevision        int64  `json:"entity_revision"`
		EstablishmentID       string `json:"establishment_id"`
		EstablishmentRevision int64  `json:"establishment_revision"`
		IssueCity             string `json:"issue_city"`
		Profile               string `json:"profile"`
		IssuedAt              string `json:"issued_at"`
		Series                int    `json:"series"`
		Number                int64  `json:"number"`
		ProviderIM            string `json:"provider_im"`
		MunicipalCode         string `json:"municipal_code"`
		Description           string `json:"description"`
		SimplesBasisPoints    *int   `json:"simples_basis_points"`
		BuyerCNPJ             string `json:"buyer_cnpj"`
		BuyerName             string `json:"buyer_name"`
		BuyerCity             string `json:"buyer_city"`
		BuyerPostalCode       string `json:"buyer_postal_code"`
		BuyerStreet           string `json:"buyer_street"`
		BuyerNumber           string `json:"buyer_number"`
		BuyerDistrict         string `json:"buyer_district"`
		NBS                   string `json:"nbs"`
		Operation             string `json:"operation"`
		CST                   string `json:"cst"`
		Classification        string `json:"classification"`
	}
	in := s.Input
	return json.Marshal(struct {
		Approval  DPSApproval
		Input     storedInput
		Day, CNPJ string
		Amount    int64
		XML       []byte
	}{s.Approval, storedInput{
		DraftReview:           in.DraftReview,
		SaleID:                in.SaleID,
		EntityID:              in.EntityID,
		EntityRevision:        in.EntityRevision,
		EstablishmentID:       in.EstablishmentID,
		EstablishmentRevision: in.EstablishmentRevision,
		IssueCity:             in.IssueCity,
		Profile:               in.Profile,
		IssuedAt:              in.IssuedAt,
		Series:                in.Series,
		Number:                in.Number,
		ProviderIM:            in.ProviderIM,
		MunicipalCode:         in.MunicipalCode,
		Description:           in.Description,
		SimplesBasisPoints:    in.SimplesBasisPoints,
		BuyerCNPJ:             in.BuyerCNPJ,
		BuyerName:             in.BuyerName,
		BuyerCity:             in.BuyerCity,
		BuyerPostalCode:       in.BuyerPostalCode,
		BuyerStreet:           in.BuyerStreet,
		BuyerNumber:           in.BuyerNumber,
		BuyerDistrict:         in.BuyerDistrict,
		NBS:                   in.NBS,
		Operation:             in.Operation,
		CST:                   in.CST,
		Classification:        in.Classification,
	}, s.Day, s.CNPJ, s.Amount, s.XML})
}

func dpsHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s dpsSource) binding(org, member, actor string) string {
	// Exclude the review day so an unchanged replay can cross midnight.
	s.Day = ""
	encoded, _ := s.privateBytes()
	raw, _ := json.Marshal([]any{"dps.v1", org, member, actor, dpsHash(encoded)})
	return dpsHash(raw)
}

func dpsSpace(s dps.Snapshot) string {
	// Do not include the organization in the issuer-wide namespace.
	return dpsHash(fmt.Appendf(nil, "DPS:2:%s:%s:%05d", s.IssueCity, s.ProviderCNPJ, s.Series))
}

func (s dpsSource) snapshot(now time.Time) (dps.Snapshot, error) {
	in := s.Input
	provider := app.Provider{EntityID: in.EntityID, EntityRevision: in.EntityRevision, EstablishmentID: in.EstablishmentID, EstablishmentRevision: in.EstablishmentRevision, CNPJ: s.CNPJ, City: in.IssueCity}
	row := app.ServiceReview{DraftID: in.DraftID, SaleID: in.SaleID, Day: s.Day, Amount: s.Amount, Issuance: "BLOCKED"}
	snap, err := in.Snapshot(provider, row, now)
	if err != nil {
		return dps.Snapshot{}, app.ErrUnavailable
	}
	raw, err := nfse.PrepareDPS(snap)
	if err != nil || !bytes.Equal(raw, s.XML) || dpsHash(raw) != s.Approval.PreviewHash {
		return dps.Snapshot{}, app.ErrUnavailable
	}
	return snap, nil
}

func (w DPSWorker) scoped(ctx context.Context, p app.Principal, work func(pgx.Tx) error) error {
	if w.Store.admitted != nil || w.Vault == nil || w.Authorize == nil || orgapi.InPilot(ctx) {
		return app.ErrLegalDenied
	}
	return journalError(w.Store.transaction(ctx, p, journalPolicy(w.lookupOnly), work))
}

// Both private journals hide database details and policy failure text.
func journalError(err error) error {
	var pg *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pg) && pg.Code == "23505", errors.Is(err, audit.ErrReused), errors.Is(err, app.ErrConflict), errors.Is(err, site.ErrUndecided):
		return app.ErrConflict
	case errors.Is(err, app.ErrLegalDenied), errors.Is(err, app.ErrForbidden):
		return app.ErrLegalDenied
	case errors.Is(err, app.ErrQuota):
		return app.ErrQuota
	case errors.Is(err, app.ErrInvalid):
		return app.ErrInvalid
	case errors.Is(err, app.ErrMissing), errors.Is(err, site.ErrUnknown):
		return app.ErrMissing
	default:
		return app.ErrUnavailable
	}
}

// oneRow turns a missing predecessor step into a conflict.
func oneRow(rows int64, err error) error {
	if err == nil && rows != 1 {
		return app.ErrConflict
	}
	return err
}

func copyDPSInput(in app.DPSPreviewInput) app.DPSPreviewInput {
	if in.SimplesBasisPoints != nil {
		in.SimplesBasisPoints = new(*in.SimplesBasisPoints)
	}
	return in
}

func (w DPSWorker) current(ctx context.Context, tx pgx.Tx, p app.Principal, a DPSApproval, in app.DPSPreviewInput) (dpsSource, dps.Snapshot, error) {
	// Check the local grant even on replay, before consuming any quota
	// or number. Restrictive INSERT policies repeat it at the durable intent.
	permitted, err := db.New(tx).FiscalPrimaryPermit(ctx, "DPS")
	if err != nil {
		return dpsSource{}, dps.Snapshot{}, app.ErrUnavailable
	}
	if !permitted {
		return dpsSource{}, dps.Snapshot{}, app.ErrLegalDenied
	}
	status, err := w.Store.status(ctx, tx, p)
	if err != nil {
		return dpsSource{}, dps.Snapshot{}, app.ErrUnavailable
	}
	if !status.CanWrite {
		return dpsSource{}, dps.Snapshot{}, app.ErrLegalDenied
	}
	reader, ok := w.Store.Authority.(app.ProviderReader)
	if !ok {
		return dpsSource{}, dps.Snapshot{}, app.ErrLegalDenied
	}
	provider, err := reader.FiscalProviderTx(ctx, tx, p, in.EstablishmentID)
	if err != nil {
		return dpsSource{}, dps.Snapshot{}, err
	}
	if err = w.Store.issuedBy(ctx, tx, p, in.DraftID, in.EstablishmentID); err != nil {
		return dpsSource{}, dps.Snapshot{}, err
	}
	row, now, err := reviewServiceTx(ctx, tx, p, in.DraftReview)
	if err != nil {
		return dpsSource{}, dps.Snapshot{}, err
	}
	snap, err := in.Snapshot(provider, row, now)
	if err != nil {
		return dpsSource{}, dps.Snapshot{}, err
	}
	xml, err := nfse.PrepareDPS(snap)
	if err != nil || !a.valid(p.Actor.AccountID, snap.Number, now) || a.PreviewHash != dpsHash(xml) || a.LeafHash != dpsHash(w.LeafDER) || len(w.LeafDER) == 0 {
		return dpsSource{}, dps.Snapshot{}, app.ErrLegalDenied
	}
	return dpsSource{Approval: a, Input: in, Day: row.Day, CNPJ: provider.CNPJ, Amount: row.Amount, XML: xml}, snap, nil
}

// Reserve commits a gap-free restricted sequence claim and the first work
// item atomically with the existing audited operation. No external I/O.
func (w DPSWorker) Reserve(ctx context.Context, p app.Principal, a DPSApproval, in app.DPSPreviewInput) (bool, error) {
	in = copyDPSInput(in)
	if !in.ValidReferences() || !audit.ValidID(a.OperationID) {
		return false, app.ErrInvalid
	}
	var replay bool
	err := w.scoped(ctx, p, func(tx pgx.Tx) error {
		src, snap, err := w.current(ctx, tx, p, a, in)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, a, copyDPSInput(in), "RESERVE") != nil {
			return app.ErrLegalDenied
		}
		if a.Supersedes != "" {
			if err := w.superseded(ctx, tx, p, a.Supersedes, in.DraftID); err != nil {
				return err
			}
		}
		org := p.Scope.OrgID().String()
		event := audit.Event{OperationID: a.OperationID, ActorID: p.Actor.AccountID, Action: dpsReserveAction, TargetType: dpsTarget, TargetID: in.DraftID, RequestHash: src.binding(org, p.Member, p.Actor.AccountID)}
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			if err := w.Store.reserveDocument(ctx, tx, p, a.OperationID); err != nil {
				return err
			}
			q := db.New(tx)
			claim := db.ClaimFiscalDPSSeriesParams{OrgID: org, SpaceKey: dpsSpace(snap), EstablishmentID: in.EstablishmentID, Series: int32(snap.Series), FirstNo: a.FirstNumber}
			if err := q.ClaimFiscalDPSSeries(ctx, claim); err != nil {
				return err
			}
			next, err := q.NextFiscalDPSNumber(ctx, db.NextFiscalDPSNumberParams(claim))
			if errors.Is(err, pgx.ErrNoRows) || err == nil && next != snap.Number {
				return app.ErrConflict
			}
			if err != nil {
				return err
			}
			raw, err := src.privateBytes()
			if err != nil {
				return app.ErrUnavailable
			}
			box, err := w.Vault.Seal(org, a.OperationID, "UNSIGNED", raw)
			if err != nil {
				return err
			}
			if a.Supersedes == "" {
				err = q.ReserveFiscalDPS(ctx, db.ReserveFiscalDPSParams{OrgID: org, OperationID: a.OperationID, DraftID: in.DraftID, MemberID: p.Member, SpaceKey: claim.SpaceKey, DpsNo: next, SourceBox: box})
			} else {
				err = oneRow(q.ReserveFiscalDPSSuccessor(ctx, db.ReserveFiscalDPSSuccessorParams{OrgID: org, OperationID: a.OperationID, DraftID: in.DraftID,
					MemberID: p.Member, SpaceKey: claim.SpaceKey, DpsNo: next, SourceBox: box, PriorOperationID: a.Supersedes}))
			}
			if err != nil {
				return err
			}
			_, err = q.BeginFiscalDPS(ctx, db.BeginFiscalDPSParams{OrgID: org, OperationID: a.OperationID, MemberID: p.Member, Expiry: a.Expires})
			if errors.Is(err, pgx.ErrNoRows) {
				return app.ErrLegalDenied
			}
			return err
		})
		if err != nil {
			return err
		}
		if replay {
			_, err = w.read(ctx, tx, p, a.OperationID)
		}
		return err
	})
	return err == nil && replay, err
}

// DPSProgress carries no fiscal identity or private bytes.
type DPSProgress struct {
	Stage            dispatch.State
	Revision, Checks int
}

type dpsJob struct {
	protectedDPS
	source   dpsSource
	snapshot dps.Snapshot
	row      db.ReadFiscalDPSRow
	signed   []byte
}

func (j dpsJob) progress() DPSProgress {
	return DPSProgress{Stage: dispatch.State(j.row.Stage), Revision: int(j.row.Revision), Checks: int(j.row.Checks)}
}

// superseded reopens the sealed refusal of the predecessor. The database
// links the same REJECTED step and draft once more (B-BR-FIS-123).
func (w DPSWorker) superseded(ctx context.Context, tx pgx.Tx, p app.Principal, op, draft string) error {
	prior, err := w.read(ctx, tx, p, op)
	if err == nil && (prior.progress().Stage != dispatch.Rejected || prior.row.DraftID != draft) {
		return app.ErrConflict
	}
	return err
}

func (w DPSWorker) read(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (dpsJob, error) {
	job, err := w.load(ctx, tx, p, op)
	if err != nil {
		return dpsJob{}, err
	}
	stage := job.progress().Stage
	switch stage {
	case dispatch.Reserved, dispatch.Signing, dispatch.Abandoned:
		return job, nil
	}
	org := p.Scope.OrgID().String()
	job.signed, err = w.Vault.Open(org, op, "SIGNED", job.row.SignedBox)
	if err != nil {
		return dpsJob{}, app.ErrUnavailable
	}
	kind := observationKind(stage)
	if kind == "" || stage == dispatch.Uncertain && len(job.row.EvidenceBox) == 0 {
		return job, nil
	}
	raw, err := w.Vault.Open(org, op, kind, job.row.EvidenceBox)
	if err != nil || !nfse.ValidEvidence(job.signed, stage, raw) {
		return dpsJob{}, app.ErrUnavailable
	}
	return job, nil
}

// load authenticates the reservation only. Abandoning needs no artifact.
func (w DPSWorker) load(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (dpsJob, error) {
	org := p.Scope.OrgID().String()
	row, err := db.New(tx).ReadFiscalDPS(ctx, db.ReadFiscalDPSParams{OrgID: org, OperationID: op})
	if errors.Is(err, pgx.ErrNoRows) {
		return dpsJob{}, app.ErrMissing
	}
	if err != nil || !row.RecordedAt.Valid || !row.DbNow.Valid {
		return dpsJob{}, app.ErrUnavailable
	}
	raw, err := w.Vault.Open(org, op, "UNSIGNED", row.SourceBox)
	var src dpsSource
	if err != nil || json.Unmarshal(raw, &src) != nil || src.Approval.OperationID != op || row.DraftID != src.Input.DraftID ||
		row.PriorOperationID != src.Approval.Supersedes || row.RequestHash != src.binding(org, row.MemberID, row.ActorID) {
		return dpsJob{}, app.ErrUnavailable
	}
	snap, err := src.snapshot(row.DbNow.Time)
	if err != nil || row.SpaceKey != dpsSpace(snap) || row.DpsNo != snap.Number {
		return dpsJob{}, app.ErrUnavailable
	}
	return dpsJob{row: row, source: src, snapshot: snap}, nil
}

func observationKind(stage dispatch.State) string {
	switch stage {
	case dispatch.Matched:
		return "NFSE"
	case dispatch.Rejected:
		return "REJECTION"
	case dispatch.Uncertain:
		return "OBSERVED"
	default:
		return ""
	}
}

func (w DPSWorker) authorizeJob(ctx context.Context, tx pgx.Tx, p app.Principal, j dpsJob, action dispatch.Action) error {
	a, in := j.source.Approval, j.source.Input
	if w.Authorize(ctx, tx, p, a, copyDPSInput(in), string(action)) != nil {
		return app.ErrLegalDenied
	}
	if action == dispatch.Sign || action == dispatch.Submit {
		if p.Member != j.row.MemberID || p.Actor.AccountID != j.row.ActorID {
			return app.ErrLegalDenied
		}
		src, _, err := w.current(ctx, tx, p, a, in)
		if err != nil {
			return err
		}
		if !bytes.Equal(src.XML, j.source.XML) {
			return app.ErrConflict
		}
	}
	return nil
}

// command names the audit event of an operator decision, or is empty.
func appendDPS(ctx context.Context, tx pgx.Tx, p app.Principal, j *dpsJob, to dispatch.State, box []byte, command string) error {
	r := &j.row
	if !dispatch.CanAppend(dispatch.State(r.Stage), to, int(r.Checks)) || dispatch.State(r.Stage) == dispatch.Review && command == "" {
		return app.ErrConflict
	}
	count := r.Checks
	if to == dispatch.Checking {
		count++
	}
	var at pgtype.Timestamptz
	var err error
	org, op := p.Scope.OrgID().String(), j.source.Approval.OperationID
	if command == "" {
		at, err = db.New(tx).AppendFiscalDPSStep(ctx, db.AppendFiscalDPSStepParams{OrgID: org, OperationID: op, MemberID: p.Member,
			Stage: string(to), Expiry: j.source.Approval.Expires, Checks: count, PriorRevision: r.Revision, EvidenceBox: box})
	} else {
		at, err = db.New(tx).CommandFiscalDPSStep(ctx, db.CommandFiscalDPSStepParams{OrgID: org, OperationID: op, MemberID: p.Member,
			Stage: string(to), Checks: count, PriorRevision: r.Revision, CommandID: command})
	}
	if err != nil {
		return err
	}
	if !at.Valid {
		return app.ErrUnavailable
	}
	r.Stage, r.Checks, r.RecordedAt = string(to), count, at
	r.Revision++
	return nil
}

func (j dpsJob) deadline(action dispatch.Action) time.Time {
	end := j.row.RecordedAt.Time.Add(dispatch.Delay(int(j.row.Checks)))
	expiry := time.Unix(j.source.Approval.Expires, 0)
	if action != dispatch.Lookup && expiry.Before(end) {
		return expiry
	}
	return end
}

// Advance takes one authorized operator step. An interrupted SENDING
// always recovers by GET. There is deliberately no retry loop.
func (w DPSWorker) Advance(ctx context.Context, p app.Principal, op string) (DPSProgress, error) {
	if !audit.ValidID(op) {
		return DPSProgress{}, app.ErrInvalid
	}
	var j dpsJob
	var action dispatch.Action
	err := w.scoped(ctx, p, func(tx pgx.Tx) error {
		var err error
		j, err = w.read(ctx, tx, p, op)
		if err != nil {
			return err
		}
		r := j.row
		action, err = dispatch.Next(dispatch.State(r.Stage), int(r.Checks), r.RecordedAt.Time, r.DbNow.Time)
		if err != nil {
			return app.ErrUnavailable
		}
		if w.lookupOnly && !dispatch.State(r.Stage).Sent() {
			return app.ErrLegalDenied
		}
		if err = w.authorizeJob(ctx, tx, p, j, action); err != nil {
			return err
		}
		switch action {
		case dispatch.Stop, dispatch.Wait:
			return nil
		case dispatch.Escalate:
			return appendDPS(ctx, tx, p, &j, dispatch.Review, nil, "")
		case dispatch.Sign:
			if w.Signer == nil || w.ApproveSignature == nil {
				return app.ErrLegalDenied
			}
			return appendDPS(ctx, tx, p, &j, dispatch.Signing, nil, "")
		case dispatch.Lookup, dispatch.Submit:
			if w.Transport == nil {
				return app.ErrUnavailable
			}
			if action == dispatch.Lookup {
				return appendDPS(ctx, tx, p, &j, dispatch.Checking, nil, "")
			}
			if nfse.VerifyDPS(j.signed, j.snapshot, w.LeafDER, r.DbNow.Time) != nil {
				return app.ErrLegalDenied
			}
			return appendDPS(ctx, tx, p, &j, dispatch.Sending, nil, "")
		}
		return app.ErrUnavailable
	})
	if err != nil {
		return DPSProgress{}, err
	}
	if action == dispatch.Stop || action == dispatch.Wait || action == dispatch.Escalate {
		return j.progress(), nil
	}
	return w.finish(ctx, p, j, action)
}

// Abandon ends an attempt that was never sent (B-BR-FIS-120). A concurrent
// send competes for the same revision, so only one of them can commit.
func (w DPSWorker) Abandon(ctx context.Context, p app.Principal, c JournalCommand) (DPSProgress, error) {
	if !c.valid(abandonReasons) {
		return DPSProgress{}, app.ErrInvalid
	}
	j, _, err := w.command(ctx, p, c, "abandoned", actionAbandon, w.load, dispatch.Abandoned)
	return j.progress(), err
}

// Reopen commits one more lookup of a reviewed attempt, then performs it.
// A replayed command performs nothing (B-BR-FIS-122).
func (w DPSWorker) Reopen(ctx context.Context, p app.Principal, c JournalCommand) (DPSProgress, error) {
	if !c.valid(reopenReasons) {
		return DPSProgress{}, app.ErrInvalid
	}
	if w.Transport == nil {
		return DPSProgress{}, app.ErrUnavailable
	}
	j, replay, err := w.command(ctx, p, c, "reopened", actionReopen, w.read, dispatch.Checking)
	if err != nil || replay {
		return j.progress(), err
	}
	return w.finish(ctx, p, j, dispatch.Lookup)
}

func (w DPSWorker) command(ctx context.Context, p app.Principal, c JournalCommand, verb, action string,
	read func(context.Context, pgx.Tx, app.Principal, string) (dpsJob, error), to dispatch.State) (j dpsJob, replay bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "DPS"); err != nil {
			return err
		}
		if j, err = read(ctx, tx, p, c.OperationID); err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, copyDPSInput(j.source.Input), action) != nil {
			return app.ErrLegalDenied
		}
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, c.event(p, dpsTarget, verb), func(ctx context.Context, tx pgx.Tx) error {
			if j.progress().Revision != c.Revision {
				return app.ErrConflict
			}
			return appendDPS(ctx, tx, p, &j, to, nil, c.CommandID)
		})
		return err
	})
	if err != nil {
		return dpsJob{}, false, err
	}
	return j, replay, nil
}

// finish performs one committed intent. Bound work to this generation and
// discard any result that arrives after a subsequent claim.
func (w DPSWorker) finish(ctx context.Context, p app.Principal, j dpsJob, action dispatch.Action) (DPSProgress, error) {
	op := j.source.Approval.OperationID
	work, cancel := context.WithDeadline(ctx, j.deadline(action))
	defer cancel()
	if work.Err() != nil {
		return DPSProgress{}, app.ErrUnavailable
	}
	var next dispatch.State
	var box []byte
	var err error
	org := p.Scope.OrgID().String()
	if action == dispatch.Sign {
		proof, e := nfse.SignDPS(work, j.snapshot, w.Signer, w.LeafDER, time.Now, w.ApproveSignature)
		if e != nil {
			return DPSProgress{}, app.ErrUnavailable
		}
		next = dispatch.Signed
		box, err = w.Vault.Seal(org, op, "SIGNED", proof.Bytes())
	} else {
		if work.Err() != nil {
			return DPSProgress{}, app.ErrUnavailable
		}
		result, evidence := w.Transport.ExchangeDPS(work, bytes.Clone(j.signed), action == dispatch.Lookup)
		next = dispatch.Uncertain
		if kind := observationKind(result); kind != "" && !(action == dispatch.Lookup && result == dispatch.Rejected) && nfse.ValidEvidence(j.signed, result, evidence) {
			next = result
			box, err = w.Vault.Seal(org, op, kind, evidence)
		}
	}
	if err != nil {
		return DPSProgress{}, app.ErrUnavailable
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		actual, e := w.read(ctx, tx, p, op)
		if e != nil {
			return e
		}
		if actual.progress() != j.progress() || actual.row.RequestHash != j.row.RequestHash || !bytes.Equal(actual.signed, j.signed) {
			return app.ErrConflict
		}
		if action == dispatch.Sign {
			if actual.row.DbNow.Time.Sub(actual.row.RecordedAt.Time) >= time.Minute {
				return app.ErrConflict
			}
			if e = w.authorizeJob(ctx, tx, p, actual, dispatch.Sign); e != nil {
				return e
			}
		} else if w.Authorize(ctx, tx, p, actual.source.Approval, copyDPSInput(actual.source.Input), "OBSERVE") != nil {
			return app.ErrLegalDenied
		}
		return appendDPS(ctx, tx, p, &j, next, box, "")
	})
	if err != nil {
		return DPSProgress{}, err
	}
	return j.progress(), nil
}
