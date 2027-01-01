package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
)

const (
	nfeTarget        = "fiscal.nfe"
	nfeReserveAction = nfeTarget + ".reserved"
)

// NFeDefinitions belongs to the private operator catalog only.
func NFeDefinitions() []audit.Definition {
	return append(commandDefinitions(nfeTarget), archiveStoredDefinition, audit.Definition{Action: nfeReserveAction, TargetType: nfeTarget})
}

// NFeWorker is never installed by the serving application. Authorize and
// Policy must perform local checks only, including independent approvals,
// exclusive ranges and provenance. Signing and transport run after commit.
// The synthetic operator provides the only submission implementation.
type NFeWorker struct {
	privateNFe
	Store     Store
	Vault     *dpsvault.GoodsVault
	Authorize func(context.Context, pgx.Tx, app.Principal, NFeApproval, app.GoodsPreviewInput, string) error
	Policy    nfe.BatchPolicy
	LeafDER   []byte
	Sign      func(context.Context, goods.Snapshot, []byte) ([]byte, error)
	Submit    func(context.Context, []byte) ([]byte, error)
	// Lookup may return a correlated reply together with an error. The
	// journal keeps it as private evidence, never as a match.
	Lookup func(context.Context, string, string) ([]byte, [32]byte, error)
	// lookupOnly is set by Recover alone.
	lookupOnly bool
}

func (w NFeWorker) scoped(ctx context.Context, p app.Principal, work func(pgx.Tx) error) error {
	if w.Store.admitted != nil || w.Vault == nil || w.Authorize == nil || !nfe.BatchPolicyPresent(w.Policy) || orgapi.InPilot(ctx) {
		return app.ErrLegalDenied
	}
	return journalError(w.Store.transaction(ctx, p, journalPolicy(w.lookupOnly), work))
}

func (w NFeWorker) current(ctx context.Context, tx pgx.Tx, p app.Principal, a NFeApproval, in app.GoodsPreviewInput, consumer string) (nfeSource, error) {
	// Check the local grant even on replay, before consuming any quota
	// or number. Restrictive INSERT policies repeat it at the durable intent.
	permitted, err := db.New(tx).FiscalPrimaryPermit(ctx, "NFE")
	if err != nil {
		return nfeSource{}, app.ErrUnavailable
	}
	if !permitted {
		return nfeSource{}, app.ErrLegalDenied
	}
	status, err := w.Store.status(ctx, tx, p)
	if err != nil {
		return nfeSource{}, app.ErrUnavailable
	}
	reader, ok := w.Store.Authority.(app.ProviderReader)
	if !ok || !status.CanWrite || len(w.LeafDER) == 0 || len(w.LeafDER) > 16<<10 || nfeHash(w.LeafDER) != a.LeafHash {
		return nfeSource{}, app.ErrLegalDenied
	}
	provider, err := reader.FiscalProviderTx(ctx, tx, p, in.EstablishmentID)
	if err != nil {
		return nfeSource{}, err
	}
	if err = w.Store.issuedBy(ctx, tx, p, in.DraftID, in.EstablishmentID); err != nil {
		return nfeSource{}, err
	}
	product, at, err := goodsDraftTx(ctx, db.New(tx), p.Scope.OrgID().String(), in.DraftID)
	if err != nil {
		return nfeSource{}, err
	}
	snapshot, err := joinNFe(in, consumer, provider, product, at)
	if err != nil {
		return nfeSource{}, err
	}
	raw, err := prepareNFe(snapshot)
	if err != nil || snapshot.Model != in.Model || !nfe.CompatibleLeaf55(w.LeafDER, snapshot.IssuedAt) ||
		!a.valid(p.Actor.AccountID, in.Number, at) || nfeHash(raw) != a.PreviewHash {
		return nfeSource{}, app.ErrLegalDenied
	}
	src := nfeSource{Approval: a, Input: in, Product: product, CNPJ: provider.CNPJ, Name: provider.Name, XML: raw}
	if in.Model == "65" {
		src.Version, src.Consumer = retailRecord, consumer
	}
	return src, nil
}

// Reserve serializes the two counters with the organization root lock.
// The issuer claim and unique indexes also fence cross-organization races.
func (w NFeWorker) Reserve(ctx context.Context, p app.Principal, a NFeApproval, in app.GoodsPreviewInput) (bool, error) {
	if in.Model != "55" {
		return false, app.ErrInvalid
	}
	return w.reserve(ctx, p, a, in, "")
}

// ReserveConsumer numbers one synthetic NFC-e with its supplement
// (B-BR-FIS-210 to 212). The approved preview hash covers the consumer
// document, which the Authorize port does not receive.
func (w NFeWorker) ReserveConsumer(ctx context.Context, p app.Principal, a NFeApproval, in app.GoodsPreviewRequest) (bool, error) {
	if in.Model != "65" || !in.IncludeQRPreview {
		return false, app.ErrInvalid
	}
	return w.reserve(ctx, p, a, in.GoodsPreviewInput, in.ConsumerDocument)
}

func (w NFeWorker) reserve(ctx context.Context, p app.Principal, a NFeApproval, in app.GoodsPreviewInput, consumer string) (bool, error) {
	if !audit.ValidID(a.OperationID) || !in.ValidReferences() {
		return false, app.ErrInvalid
	}
	var replay bool
	err := w.scoped(ctx, p, func(tx pgx.Tx) error {
		src, err := w.current(ctx, tx, p, a, in, consumer)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, a, in, "RESERVE") != nil {
			return app.ErrLegalDenied
		}
		if a.Supersedes != "" {
			if err := w.superseded(ctx, tx, p, a.Supersedes, in.DraftID); err != nil {
				return err
			}
		}
		org := p.Scope.OrgID().String()
		event := audit.Event{OperationID: a.OperationID, ActorID: p.Actor.AccountID, Action: nfeReserveAction, TargetType: nfeTarget, TargetID: in.DraftID, RequestHash: src.binding(org, p.Member, p.Actor.AccountID)}
		replay, err = w.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			if err := w.Store.reserveDocument(ctx, tx, p, a.OperationID); err != nil {
				return err
			}
			return w.claim(ctx, db.New(tx), org, p.Member, src)
		})
		if err == nil && replay {
			_, err = w.read(ctx, tx, p, a.OperationID)
		}
		return err
	})
	return err == nil && replay, err
}

func (w NFeWorker) claim(ctx context.Context, q *db.Queries, org, member string, s nfeSource) error {
	a, in, key := s.Approval, s.Input, s.issuer()
	issuer := db.ClaimFiscalNFeIssuerParams{OrgID: org, IssuerKey: key, EstablishmentID: in.EstablishmentID, FirstLot: a.FirstLot, Model: in.Model}
	if err := q.ClaimFiscalNFeIssuer(ctx, issuer); err != nil {
		return err
	}
	series := db.ClaimFiscalNFeSeriesParams{OrgID: org, IssuerKey: key, Series: int32(in.Series), FirstNo: a.FirstNumber}
	if err := q.ClaimFiscalNFeSeries(ctx, series); err != nil {
		return err
	}
	pair, err := q.NextFiscalNFeNumbers(ctx, db.NextFiscalNFeNumbersParams{OrgID: org, IssuerKey: key, EstablishmentID: in.EstablishmentID,
		FirstLot: a.FirstLot, Series: series.Series, FirstNo: series.FirstNo})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !a.numbering(in.Number).Next(pair.NextNo, pair.NextLot) {
		return app.ErrConflict
	}
	if err != nil {
		return err
	}
	raw, err := s.privateBytes()
	if err != nil {
		return app.ErrUnavailable
	}
	box, err := w.Vault.ForModel(in.Model).Seal(org, a.OperationID, "UNSIGNED", raw)
	if err != nil {
		return app.ErrUnavailable
	}
	if a.Supersedes == "" {
		err = q.ReserveFiscalNFe(ctx, db.ReserveFiscalNFeParams{OrgID: org, OperationID: a.OperationID, DraftID: in.DraftID, MemberID: member,
			IssuerKey: key, Series: series.Series, NfeNo: pair.NextNo, LotNo: pair.NextLot, SourceBox: box})
	} else {
		err = oneRow(q.ReserveFiscalNFeSuccessor(ctx, db.ReserveFiscalNFeSuccessorParams{OrgID: org, OperationID: a.OperationID, DraftID: in.DraftID, MemberID: member,
			IssuerKey: key, Series: series.Series, NfeNo: pair.NextNo, LotNo: pair.NextLot, SourceBox: box, PriorOperationID: a.Supersedes}))
	}
	if err != nil {
		return err
	}
	_, err = q.BeginFiscalNFe(ctx, db.BeginFiscalNFeParams{OrgID: org, OperationID: a.OperationID, MemberID: member, Expiry: a.Expires})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrLegalDenied
	}
	return err
}

type NFeProgress struct {
	Stage            dispatch.State
	Revision, Checks int
}

type nfeJob struct {
	privateNFe
	row      db.ReadFiscalNFeRow
	source   nfeSource
	snapshot goods.Snapshot
	signed   []byte
	receipt  []byte // The opened evidence of a MATCHED step.
	batch    *nfe.Batch55
}

func (j nfeJob) progress() NFeProgress {
	return NFeProgress{Stage: dispatch.State(j.row.Stage), Revision: int(j.row.Revision), Checks: int(j.row.Checks)}
}

// superseded reopens the sealed refusal of the predecessor. The database
// links the same REJECTED step and draft once more (B-BR-FIS-123).
func (w NFeWorker) superseded(ctx context.Context, tx pgx.Tx, p app.Principal, op, draft string) error {
	prior, err := w.read(ctx, tx, p, op)
	if err == nil && (prior.progress().Stage != dispatch.Rejected || prior.row.DraftID != draft) {
		return app.ErrConflict
	}
	return err
}

// load reconstructs from authenticated artifacts, never from a mutable sale.
// Recheck every join key and the original actor binding before returning.
// Abandoning needs only this part of the record.
func (w NFeWorker) load(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (nfeJob, error) {
	org := p.Scope.OrgID().String()
	r, err := db.New(tx).ReadFiscalNFe(ctx, db.ReadFiscalNFeParams{OrgID: org, OperationID: op})
	if errors.Is(err, pgx.ErrNoRows) {
		return nfeJob{}, app.ErrMissing
	}
	if err != nil || !r.RecordedAt.Valid || !r.DbNow.Valid {
		return nfeJob{}, app.ErrUnavailable
	}
	raw, err := w.Vault.ForModel(r.Model).Open(org, op, "UNSIGNED", r.SourceBox)
	var src nfeSource
	if err != nil || json.Unmarshal(raw, &src) != nil {
		return nfeJob{}, app.ErrUnavailable
	}
	encoded, err := src.privateBytes()
	a, in := src.Approval, src.Input
	if err != nil || !bytes.Equal(raw, encoded) || !src.versioned() || in.Model != r.Model || a.OperationID != op || in.DraftID != r.DraftID || a.Supersedes != r.PriorOperationID || in.EstablishmentID != r.EstablishmentID ||
		src.issuer() != r.IssuerKey || in.Series != int(r.Series) || int64(in.Number) != r.NfeNo || a.Lot != r.LotNo ||
		a.FirstNumber != r.FirstNo || a.FirstLot != r.FirstLot || src.binding(org, r.MemberID, r.ActorID) != r.RequestHash {
		return nfeJob{}, app.ErrUnavailable
	}
	snapshot, err := src.snapshot(r.DbNow.Time)
	if err != nil {
		return nfeJob{}, err
	}
	return nfeJob{row: r, source: src, snapshot: snapshot}, nil
}

func (w NFeWorker) read(ctx context.Context, tx pgx.Tx, p app.Principal, op string) (nfeJob, error) {
	j, err := w.load(ctx, tx, p, op)
	if err != nil {
		return nfeJob{}, err
	}
	org, r := p.Scope.OrgID().String(), j.row
	switch j.progress().Stage {
	case dispatch.Abandoned:
		return j, nil
	case dispatch.Reserved, dispatch.Signing:
		if len(r.SignedBox) != 0 {
			return nfeJob{}, app.ErrUnavailable
		}
		return j, nil
	case dispatch.Signed, dispatch.Sending, dispatch.Checking, dispatch.Uncertain, dispatch.Matched, dispatch.Rejected, dispatch.Review:
	default:
		return nfeJob{}, app.ErrUnavailable
	}
	j.signed, err = w.Vault.ForModel(r.Model).Open(org, op, "SIGNED", r.SignedBox)
	if err != nil {
		return nfeJob{}, app.ErrUnavailable
	}
	j.batch, err = w.checkedBatch(ctx, j, j.signed)
	if err != nil {
		return nfeJob{}, app.ErrUnavailable
	}
	stage := j.progress().Stage
	kind := nfeEvidenceKind(stage)
	if kind == "" || stage == dispatch.Uncertain && len(r.EvidenceBox) == 0 {
		return j, nil
	}
	raw, err := w.Vault.ForModel(r.Model).Open(org, op, kind, r.EvidenceBox)
	if err != nil || !validNFeEvidence(ctx, j, stage, raw) {
		return nfeJob{}, app.ErrUnavailable
	}
	if stage == dispatch.Matched {
		j.receipt = raw
	}
	return j, nil
}
