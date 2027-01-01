package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/archive"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	archiveTarget       = "fiscal.archive"
	documentTarget      = "fiscal.document"
	archiveListedAction = "fiscal.archive.listed"
	archiveOpenedAction = "fiscal.archive.opened"
	archivePlacedAction = "fiscal.archive.hold_placed"
	archiveLiftedAction = "fiscal.archive.hold_released"
	archiveStoredAction = "fiscal.archive.stored"

	archivePageSize = 50
)

// ArchiveDefinitions are the audited reads and holds of the serving API.
func ArchiveDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: archiveListedAction, TargetType: archiveTarget},
		{Action: archiveOpenedAction, TargetType: documentTarget},
		{Action: archivePlacedAction, TargetType: documentTarget},
		{Action: archiveLiftedAction, TargetType: documentTarget},
	}
}

// ArchiveStore reads stored documents (B-BR-FIS-251 to 253). It has no way to
// add, replace or remove one. Reads ask for no subscription: a company keeps
// its documents when it stops paying.
type ArchiveStore struct {
	Store Store
	Files app.ArchiveFiles
	Term  archive.Term
}

var _ app.Archive = ArchiveStore{}

// record appends one audited read under an identifier that the server made.
func (a ArchiveStore) record(ctx context.Context, tx pgx.Tx, p app.Principal, action, target, id string, detail ...string) error {
	operation, err := jobs.NewUUIDv4()
	if err != nil {
		return app.ErrUnavailable
	}
	raw, err := json.Marshal([]any{"fiscal.archive.read.v1", p.Scope.OrgID().String(), p.Member, action, id, detail})
	if err != nil {
		return app.ErrUnavailable
	}
	sum := sha256.Sum256(raw)
	event := audit.Event{OperationID: operation, ActorID: p.Actor.AccountID, Action: action, TargetType: target, TargetID: id, RequestHash: hex.EncodeToString(sum[:])}
	replay, err := a.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(context.Context, pgx.Tx) error { return nil })
	if err != nil || replay {
		return app.ErrUnavailable
	}
	return nil
}

func (a ArchiveStore) document(row db.FiscalArchivedRow, today string) (app.ArchivedDocument, error) {
	kept, err := archive.Decide(row.StartsOn, today, a.Term, archive.HeldAt(int(row.HoldRevision)))
	if err != nil {
		return app.ArchivedDocument{}, app.ErrUnavailable
	}
	return app.ArchivedDocument{ID: row.DocumentID, Model: row.Model, Series: int(row.Series), Number: row.DocumentNo, StartsOn: row.StartsOn,
		SHA256: row.ContentSha256, Bytes: int64(row.ContentBytes), HoldRevision: int(row.HoldRevision), RetentionState: kept.State, RetentionUntil: kept.Until}, nil
}

func (a ArchiveStore) ArchiveList(ctx context.Context, p app.Principal, in app.ArchiveQuery, pos app.ArchivePosition) (app.ArchivePage, error) {
	since, ok := app.ArchiveMonth(in.Month)
	if !ok || !a.Term.Valid() || (pos.ID == "") != (pos.StartsOn == "") || pos.ID != "" && !audit.ValidID(pos.ID) {
		return app.ArchivePage{}, app.ErrInvalid
	}
	out := app.ArchivePage{Month: in.Month, TermMonths: int(a.Term), Items: []app.ArchivedDocument{}}
	org := p.Scope.OrgID().String()
	err := a.Store.transaction(ctx, p, app.DocumentPolicy(app.ReadDocument), func(tx pgx.Tx) error {
		q := db.New(tx)
		today, err := q.FiscalToday(ctx, org)
		if err != nil {
			return app.ErrUnavailable
		}
		rows, err := q.FiscalArchiveMonth(ctx, db.FiscalArchiveMonthParams{OrgID: org, Since: pgtype.Date{Time: since, Valid: true},
			UntilAt: pgtype.Date{Time: since.AddDate(0, 1, 0), Valid: true}, AsOf: pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true},
			AfterDay: pos.StartsOn, AfterID: pos.ID, RowLimit: archivePageSize + 1})
		if err != nil {
			return err
		}
		for _, row := range rows[:min(len(rows), archivePageSize)] {
			item, err := a.document(db.FiscalArchivedRow(row), today)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		if len(rows) > archivePageSize {
			last := out.Items[archivePageSize-1]
			out.More, out.Next = true, app.ArchivePosition{StartsOn: last.StartsOn, ID: last.ID}
		}
		return a.record(ctx, tx, p, archiveListedAction, archiveTarget, org, in.Month, pos.StartsOn, pos.ID)
	})
	if err != nil {
		return app.ArchivePage{}, err
	}
	return out, nil
}

// ArchiveOpen commits the audit event before it asks the storage for the file.
// A missing or altered file is refused and never served.
func (a ArchiveStore) ArchiveOpen(ctx context.Context, p app.Principal, id string) (app.ArchivedFile, error) {
	if !audit.ValidID(id) {
		return app.ArchivedFile{}, app.ErrInvalid
	}
	if a.Files == nil {
		return app.ArchivedFile{}, app.ErrUnavailable
	}
	var item app.ArchivedDocument
	org := p.Scope.OrgID().String()
	err := a.Store.transaction(ctx, p, app.DocumentPolicy(app.ReadDocument), func(tx pgx.Tx) error {
		row, err := archived(ctx, tx, org, id)
		if err != nil {
			return err
		}
		item = app.ArchivedDocument{ID: row.DocumentID, Model: row.Model, Series: int(row.Series), Number: row.DocumentNo, SHA256: row.ContentSha256, Bytes: int64(row.ContentBytes)}
		return a.record(ctx, tx, p, archiveOpenedAction, documentTarget, id, row.ContentSha256)
	})
	if err != nil {
		return app.ArchivedFile{}, err
	}
	raw, err := a.Files.Get(ctx, p.Scope, app.ArchiveObject{DocumentID: item.ID, SHA256: item.SHA256, Bytes: item.Bytes})
	if err != nil {
		return app.ArchivedFile{}, app.ErrUnavailable
	}
	return app.ArchivedFile{ID: item.ID, Name: item.FileName(), SHA256: item.SHA256, XML: string(raw)}, nil
}

func archived(ctx context.Context, tx pgx.Tx, org, id string) (db.FiscalArchivedRow, error) {
	row, err := db.New(tx).FiscalArchived(ctx, db.FiscalArchivedParams{OrgID: org, DocumentID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, app.ErrMissing
	}
	return row, err
}

// ArchiveHold places or lifts one legal hold. The company root lock orders the
// commands and the revision refuses one prepared against an older state.
func (a ArchiveStore) ArchiveHold(ctx context.Context, p app.Principal, id string, in app.HoldInput) (bool, error) {
	if !audit.ValidID(id) || !in.Valid() {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	raw, err := json.Marshal([]any{"fiscal.archive.hold.v1", org, p.Member, in})
	if err != nil {
		return false, app.ErrUnavailable
	}
	sum := sha256.Sum256(raw)
	action := archivePlacedAction
	if in.Action == archive.Release {
		action = archiveLiftedAction
	}
	event := audit.Event{OperationID: id, ActorID: p.Actor.AccountID, Action: action, TargetType: documentTarget, TargetID: in.DocumentID, RequestHash: hex.EncodeToString(sum[:])}
	var replay bool
	err = a.Store.transaction(ctx, p, app.DocumentPolicy(app.HoldDocument), func(tx pgx.Tx) error {
		var err error
		replay, err = a.Store.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			row, err := archived(ctx, tx, org, in.DocumentID)
			if err != nil {
				return err
			}
			next, err := archive.Next(int(row.HoldRevision), *in.Revision, in.Action, in.Reason)
			if errors.Is(err, archive.ErrStale) {
				return app.ErrHoldChanged
			}
			if err != nil {
				return app.ErrInvalid
			}
			return db.New(tx).FiscalArchiveHold(ctx, db.FiscalArchiveHoldParams{OrgID: org, OperationID: id, DocumentID: in.DocumentID,
				Revision: int32(next), Action: string(in.Action), Reason: string(in.Reason), Member: p.Member})
		})
		return err
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.TableName == "org_fiscal_archive_holds" {
		return false, app.ErrHoldChanged
	}
	return replay, err
}

// receiptDay is the calendar day in the offset that the authority wrote.
func receiptDay(at time.Time) string { return at.Format(time.DateOnly) }
