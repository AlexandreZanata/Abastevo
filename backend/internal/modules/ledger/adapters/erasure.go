package adapters

import (
	"context"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/ledger"
	"github.com/jackc/pgx/v5/pgtype"
)

// EraseAccountBatch removes up to limit rows of each kind of ledger content of
// a deleted account and reports whether nothing is left (B-BR-PR12a). The
// deletion itself refuses new writes, so batches converge.
func (s *Store) EraseAccountBatch(ctx context.Context, accountID string, limit int) (bool, error) {
	if !validLedgerID(accountID) || limit < 1 || limit > 5000 {
		return false, errInvalid()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, errUnavailable()
	}
	defer rollback(tx)
	query := q.New(tx)
	id, rows := uid(accountID), int32(limit)
	done := true
	for _, erase := range []func() (int64, error){
		func() (int64, error) {
			return query.EraseLedgerRecordsBatch(ctx, q.EraseLedgerRecordsBatchParams{AccountID: id, RowLimit: rows})
		},
		func() (int64, error) {
			return query.PurgeLedgerOperationsBatch(ctx, q.PurgeLedgerOperationsBatchParams{AccountID: id, RowLimit: rows})
		},
		func() (int64, error) {
			return query.ClearLedgerGapsBatch(ctx, q.ClearLedgerGapsBatchParams{AccountID: id, RowLimit: rows})
		},
		func() (int64, error) {
			return query.ClearLedgerSegmentsBatch(ctx, q.ClearLedgerSegmentsBatchParams{AccountID: id, RowLimit: rows})
		},
		func() (int64, error) {
			return query.ClearLedgerReportsBatch(ctx, q.ClearLedgerReportsBatchParams{AccountID: id, RowLimit: rows})
		},
	} {
		n, err := erase()
		if err != nil {
			return false, errUnavailable()
		}
		done = done && n < int64(limit)
	}
	if err = query.ClearLedgerConsent(ctx, id); err != nil {
		return false, errUnavailable()
	}
	if err = tx.Commit(ctx); err != nil {
		return false, errUnavailable()
	}
	return done, nil
}

// ContentAccounts returns which of the accounts still hold ledger content.
func (s *Store) ContentAccounts(ctx context.Context, accountIDs []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids := make([]pgtype.UUID, len(accountIDs))
	for i, id := range accountIDs {
		ids[i] = uid(id)
	}
	rows, err := q.New(s.Pool).LedgerContentAccounts(ctx, ids)
	if err != nil {
		return nil, errUnavailable()
	}
	found := make([]string, len(rows))
	for i, id := range rows {
		found[i] = ledgerIDString(id)
	}
	return found, nil
}
