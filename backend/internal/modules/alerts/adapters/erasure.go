package adapters

import (
	"context"
	"errors"
	"fmt"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/alerts"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// lockActiveAlertOwner is the lock of every write that adds alert content: it
// shares the account row, so a committed deletion refuses the write and the
// erasure that follows leaves nothing behind (B-BR-PR12a).
func lockActiveAlertOwner(ctx context.Context, tx pgx.Tx, accountID string) error {
	if _, err := q.New(tx).LockLiveAccount(ctx, uid(accountID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound()
		}
		return errUnavailable()
	}
	return nil
}

// EraseAccountBatch removes up to limit rows of each kind of alert content of a
// deleted account and reports whether nothing is left (B-BR-PR12a).
func (s *Store) EraseAccountBatch(ctx context.Context, accountID string, limit int) (bool, error) {
	if !validID(accountID) || limit < 1 || limit > 5000 {
		return false, errInvalid()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("alerts: erase: begin: %w", err)
	}
	defer rollback(tx)
	query := q.New(tx)
	id, rows := uid(accountID), int32(limit)
	if _, err = query.LockDeletedAccount(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("alerts: account is not deleted: %w", errNotFound())
		}
		return false, fmt.Errorf("alerts: erase: lock account: %w", err)
	}
	for _, step := range []struct {
		kind  string
		erase func() (int64, error)
	}{
		{"rules", func() (int64, error) {
			return query.EraseAlertRulesBatch(ctx, q.EraseAlertRulesBatchParams{AccountID: id, RowLimit: rows})
		}},
		{"inbox", func() (int64, error) {
			return query.EraseAlertInboxBatch(ctx, q.EraseAlertInboxBatchParams{AccountID: id, RowLimit: rows})
		}},
		{"operations", func() (int64, error) {
			return query.PurgeAlertOperationsBatch(ctx, q.PurgeAlertOperationsBatchParams{AccountID: id, RowLimit: rows})
		}},
		{"push tokens", func() (int64, error) {
			return query.PurgeAlertPushTokensBatch(ctx, q.PurgeAlertPushTokensBatchParams{AccountID: id, RowLimit: rows})
		}},
	} {
		if _, err := step.erase(); err != nil {
			return false, fmt.Errorf("alerts: erase %s: %w", step.kind, err)
		}
	}
	// A short batch does not prove the end: retention may remove rows the batch
	// had picked. Only what is left does.
	left, err := query.AlertContentAccounts(ctx, []pgtype.UUID{id})
	if err != nil {
		return false, fmt.Errorf("alerts: erase: check what is left: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("alerts: erase: commit: %w", err)
	}
	return len(left) == 0, nil
}

// ContentAccounts returns which of the accounts still hold alert content.
func (s *Store) ContentAccounts(ctx context.Context, accountIDs []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids := make([]pgtype.UUID, len(accountIDs))
	for i, id := range accountIDs {
		ids[i] = uid(id)
	}
	rows, err := q.New(s.Pool).AlertContentAccounts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("alerts: count content: %w", err)
	}
	found := make([]string, len(rows))
	for i, id := range rows {
		found[i] = idString(id)
	}
	return found, nil
}
