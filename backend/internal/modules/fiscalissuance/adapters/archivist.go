package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// archiveStoredDefinition belongs to the restricted operator alone.
var archiveStoredDefinition = audit.Definition{Action: archiveStoredAction, TargetType: documentTarget}

// receipted is the exact XML of a finished document and the instant on the
// receipt of its authority.
type receipted struct {
	model string
	raw   []byte
	at    time.Time
}

func (r receipted) valid() bool {
	return len(r.raw) > 0 && len(r.raw) <= app.MaxArchivedBytes && !r.at.IsZero()
}

// Archive copies the finished document of one job to private storage and then
// registers it (B-BR-FIS-251). It sends nothing to an authority and uses no
// signer. A repeat finds the same file and the same row.
func (w NFeWorker) Archive(ctx context.Context, p app.Principal, operation string, files app.ArchiveFiles) error {
	return store(ctx, p, operation, files, w.Store, w.scoped, func(ctx context.Context, tx pgx.Tx) (receipted, error) {
		job, err := w.read(ctx, tx, p, operation)
		if err != nil {
			return receipted{}, err
		}
		if job.progress().Stage != dispatch.Matched {
			return receipted{}, app.ErrConflict
		}
		// read opened the evidence under the job's model (55 or 65).
		raw := job.receipt
		if !validNFeReceipt(ctx, job.batch, job.row.Checks > 0, raw) {
			return receipted{}, app.ErrUnavailable
		}
		soap := raw[receiptHeader : receiptHeader+int(binary.BigEndian.Uint32(raw[1+sha256.Size:receiptHeader]))]
		var result nfe.Archive55
		if job.row.Checks > 0 {
			result, err = job.batch.MatchLookup(ctx, soap, [32]byte(raw[1:]))
		} else {
			result, err = job.batch.Match(ctx, soap)
		}
		if err != nil {
			return receipted{}, app.ErrUnavailable
		}
		return receipted{model: job.source.Input.Model, raw: result.Processed, at: result.Protocol.ReceivedAt}, nil
	}, func(ctx context.Context, q *db.Queries, r receipted, object app.ArchiveObject, command string) error {
		return oneRow(q.FiscalArchiveNFe(ctx, db.FiscalArchiveNFeParams{OrgID: p.Scope.OrgID().String(), DocumentID: operation, CommandID: command, Member: p.Member,
			Model: r.model, ContentSha256: object.SHA256, ContentBytes: int32(object.Bytes), ReceivedAt: pgtype.Timestamptz{Time: r.at, Valid: true}, StartsOn: receiptDay(r.at)}))
	})
}

// Archive does the same for a service document. The first evidence format did
// not keep the instant of the reply, so it is refused rather than guessed.
func (w DPSWorker) Archive(ctx context.Context, p app.Principal, operation string, files app.ArchiveFiles) error {
	return store(ctx, p, operation, files, w.Store, w.scoped, func(ctx context.Context, tx pgx.Tx) (receipted, error) {
		job, err := w.read(ctx, tx, p, operation)
		if err != nil {
			return receipted{}, err
		}
		if job.progress().Stage != dispatch.Matched {
			return receipted{}, app.ErrConflict
		}
		raw, err := w.Vault.Open(p.Scope.OrgID().String(), operation, observationKind(dispatch.Matched), job.row.EvidenceBox)
		if err != nil {
			return receipted{}, app.ErrUnavailable
		}
		evidence, ok := nfse.ReadEvidence(job.signed, dispatch.Matched, raw)
		if !ok {
			return receipted{}, app.ErrUnavailable
		}
		return receipted{model: "NFSE", raw: evidence.XML, at: evidence.ProcessedAt}, nil
	}, func(ctx context.Context, q *db.Queries, r receipted, object app.ArchiveObject, command string) error {
		return oneRow(q.FiscalArchiveDPS(ctx, db.FiscalArchiveDPSParams{OrgID: p.Scope.OrgID().String(), DocumentID: operation, CommandID: command, Member: p.Member,
			ContentSha256: object.SHA256, ContentBytes: int32(object.Bytes), ReceivedAt: pgtype.Timestamptz{Time: r.at, Valid: true}, StartsOn: receiptDay(r.at)}))
	})
}

type scopedWork func(context.Context, app.Principal, func(pgx.Tx) error) error

// store writes the file before the row. A crash between them leaves a private
// file that no row names, and the repeat finishes with the same digest. No
// transaction waits for the storage.
func store(ctx context.Context, p app.Principal, operation string, files app.ArchiveFiles, s Store, scoped scopedWork,
	open func(context.Context, pgx.Tx) (receipted, error), insert func(context.Context, *db.Queries, receipted, app.ArchiveObject, string) error,
) error {
	if _, process := s.Authority.(app.ProcessAuthority); process {
		return app.ErrLegalDenied
	}
	if !audit.ValidID(operation) {
		return app.ErrInvalid
	}
	if files == nil {
		return app.ErrUnavailable
	}
	var document receipted
	if err := scoped(ctx, p, func(tx pgx.Tx) (err error) {
		document, err = open(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	if !document.valid() {
		return app.ErrUnavailable
	}
	object, err := app.ArchiveObjectFor(operation, document.raw)
	if err != nil {
		return app.ErrUnavailable
	}
	if err := files.Put(ctx, p.Scope, object, document.raw); err != nil {
		return app.ErrUnavailable
	}
	command := archiveCommand(p.Scope.OrgID().String(), operation)
	raw, err := json.Marshal([]any{"fiscal.archive.store.v1", p.Scope.OrgID().String(), document.model, operation, object.SHA256, object.Bytes, document.at.UTC()})
	if err != nil {
		return app.ErrUnavailable
	}
	event := audit.Event{OperationID: command, ActorID: p.Actor.AccountID, Action: archiveStoredAction, TargetType: documentTarget, TargetID: operation, RequestHash: dpsHash(raw)}
	return scoped(ctx, p, func(tx pgx.Tx) error {
		_, err := s.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			return insert(ctx, db.New(tx), document, object, command)
		})
		return err
	})
}

// archiveCommand names the one archive command of a document, so a repeat by
// any process is the same operation.
func archiveCommand(org, operation string) string {
	sum := sha256.Sum256([]byte("fiscal.archive.v1:" + org + ":" + operation))
	sum[6], sum[8] = sum[6]&0x0f|0x80, sum[8]&0x3f|0x80
	id := hex.EncodeToString(sum[:16])
	return fmt.Sprintf("%s-%s-%s-%s-%s", id[:8], id[8:12], id[12:16], id[16:20], id[20:])
}
