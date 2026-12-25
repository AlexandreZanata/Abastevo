package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	dbmoderation "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/moderation"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
)

// RecordAction appends one audit record, moves the case to its derived
// status and runs the caller's downstream effects in a single transaction
// (B-BR-012): the audit, the eligibility change and any downstream job
// commit together or not at all, and raw history is never edited. Closed
// cases refuse through the guarded transition. The job kind/payload/dedupe
// arrive from the application caller so this package stays decoupled from
// downstream consumers; an empty kind means the decision has no job, and
// the callback still applies its other effects.
func (s *Store) RecordAction(ctx context.Context, a domain.Action, toStatus, kind string, payload []byte, dedupe string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id, err := recordAction(ctx, tx, a, toStatus, kind, payload, dedupe, enqueue)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

// InTx records actions inside a transaction that the caller owns, such as an
// audited backoffice mutation (B-BR-BO-21).
type InTx struct {
	Store *Store
	Tx    pgx.Tx
}

// Get reads the case in the same transaction.
func (t InTx) Get(ctx context.Context, id string) (domain.Case, error) {
	return getCase(ctx, dbmoderation.New(t.Tx), id)
}

// RecordAction is Store.RecordAction without its own commit.
func (t InTx) RecordAction(ctx context.Context, a domain.Action, toStatus, kind string, payload []byte, dedupe string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) (string, error) {
	return recordAction(ctx, t.Tx, a, toStatus, kind, payload, dedupe, enqueue)
}

func recordAction(ctx context.Context, tx pgx.Tx, a domain.Action, toStatus, kind string, payload []byte, dedupe string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) (string, error) {
	uid, err := mustUUID(a.ID)
	if err != nil {
		return "", err
	}
	caseUUID, err := mustUUID(a.CaseID)
	if err != nil {
		return "", err
	}
	tq := dbmoderation.New(tx)
	// Acquire downstream observation locks before case locks, matching reports.
	// All effects roll back if the guarded case transition later refuses.
	if enqueue != nil {
		if err := enqueue(ctx, tx, kind, payload, dedupe); err != nil {
			return "", err
		}
	}
	if _, err := tq.InsertAction(ctx, dbmoderation.InsertActionParams{
		ID: uid, CaseID: caseUUID, ActorID: a.ActorID, Action: a.Action,
		Reason: a.Reason, OccurredAt: pgTime(a.OccurredAt),
		PolicyVersion: a.PolicyVersion,
	}); err != nil {
		return "", err
	}
	moved, err := tq.TransitionCase(ctx, dbmoderation.TransitionCaseParams{
		ID: caseUUID, Status: toStatus,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrTerminalCase
		}
		return "", err
	}
	_ = moved
	return a.ID, nil
}

// GetAction returns one audit record by ID.
func (s *Store) GetAction(ctx context.Context, id string) (domain.Action, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return domain.Action{}, err
	}
	row, err := dbmoderation.New(s.pool).GetAction(ctx, uid)
	if err != nil {
		return domain.Action{}, err
	}
	return domain.Action{
		ID: uuidString(row.ID), CaseID: uuidString(row.CaseID),
		ActorID: row.ActorID, Action: row.Action, Reason: row.Reason,
		OccurredAt: row.OccurredAt.Time, PolicyVersion: row.PolicyVersion,
	}, nil
}

// ListActions returns one case's audit history oldest-first for review
// and rebuilds.
func (s *Store) ListActions(ctx context.Context, caseID string) ([]domain.Action, error) {
	uid, err := mustUUID(caseID)
	if err != nil {
		return nil, err
	}
	rows, err := dbmoderation.New(s.pool).ListActionsByCase(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Action, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Action{
			ID: uuidString(row.ID), CaseID: uuidString(row.CaseID),
			ActorID: row.ActorID, Action: row.Action, Reason: row.Reason,
			OccurredAt: row.OccurredAt.Time, PolicyVersion: row.PolicyVersion,
		})
	}
	return out, nil
}

// PurgeClosedCases deletes long-closed cases with their audit rows in
// bounded batches (P07-T05 retention), oldest first. A case and its
// audit rows go in one transaction, so neither is ever left without the
// other; a case locked by another session waits for the next run. The
// run reports the total plus the oldest closure observed before purging
// (zero time when nothing was due). Only RESOLVED/REJECTED cases whose
// last action, the one that closed them, is older than the cutoff go; a
// closed case without any action counts from its opening. Open and
// triaged cases are never touched.
func (s *Store) PurgeClosedCases(ctx context.Context, cutoff time.Time, batch int32) (cases, actions int64, oldest time.Time, err error) {
	q := dbmoderation.New(s.pool)
	ts, oerr := q.OldestClosedCase(ctx, pgTime(cutoff))
	if oerr != nil && !errors.Is(oerr, pgx.ErrNoRows) {
		return 0, 0, time.Time{}, oerr
	}
	oldest = ts.Time
	// The zero cursor is before every case.
	page := dbmoderation.DueClosedCasesParams{
		Cutoff: pgTime(cutoff), Batch: batch,
		AfterOpenedAt: pgtype.Timestamptz{Valid: true}, AfterID: pgtype.UUID{Valid: true},
	}
	for {
		var na, nc int64
		var due []dbmoderation.DueClosedCasesRow
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			q := dbmoderation.New(tx)
			if due, err = q.DueClosedCases(ctx, page); err != nil || len(due) == 0 {
				return err
			}
			ids := make([]pgtype.UUID, 0, len(due))
			for _, c := range due {
				ids = append(ids, c.ID)
			}
			if ids, err = q.LockCases(ctx, ids); err != nil {
				return err
			}
			if na, err = q.PurgeCaseActions(ctx, ids); err != nil {
				return err
			}
			nc, err = q.PurgeCases(ctx, ids)
			return err
		}); err != nil {
			return cases, actions, oldest, err
		}
		cases, actions = cases+nc, actions+na
		if len(due) < int(batch) {
			return cases, actions, oldest, nil
		}
		last := due[len(due)-1]
		page.AfterOpenedAt, page.AfterID = last.OpenedAt, last.ID
	}
}
