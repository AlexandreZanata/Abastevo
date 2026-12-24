package adapters

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// DiscardAccountExports removes, in the caller's erasure transaction, the
// copies the account export holds of what is being erased (EXP-06): ready
// bytes go and an open request fails, so its job writes nothing more. The
// expiry marks a request the person cancelled, which still counts for the
// daily limit. It takes the account row first, as every export write does.
func DiscardAccountExports(ctx context.Context, tx pgx.Tx, accountID string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id = $1 FOR NO KEY UPDATE`, accountID); err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	if _, err := tx.Exec(ctx, `WITH gone AS (
			UPDATE account_export_requests SET status = CASE WHEN status = 'REQUESTED' THEN 'FAILED' ELSE status END,
				chunk_count = 0, expires_at = LEAST(expires_at, now())
			WHERE account_id = $1 AND (status = 'REQUESTED' OR chunk_count > 0) RETURNING id)
		DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM gone)`, accountID); err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	return nil
}

// discardBoundExports does the same for every account that holds or held a
// contributor identity whose erasure was asked for or has ended: an earlier
// holder's document has the prices of its own period. One order of accounts
// keeps two erasures from waiting for each other.
func discardBoundExports(ctx context.Context, tx pgx.Tx, contributorID string) error {
	rows, err := tx.Query(ctx, `SELECT account_id::text FROM account_contributor_bindings WHERE contributor_id = $1
		UNION SELECT account_id::text FROM account_binding_audit WHERE contributor_id = $1 ORDER BY 1`, contributorID)
	if err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	for _, account := range accounts {
		if err := DiscardAccountExports(ctx, tx, account); err != nil {
			return err
		}
	}
	return nil
}
