package adapters

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DiscardAccountExports removes, in the caller's erasure transaction, the
// copies the account export holds of what is being erased (EXP-06): ready
// bytes go and an open request fails, so its job writes nothing more. The
// expiry marks a request the person cancelled, which still counts for the
// daily limit. It takes the account row first, as every export write does.
func DiscardAccountExports(ctx context.Context, tx pgx.Tx, accountID string) error {
	return discardExports(ctx, tx, accountID, nil)
}

// discardExports leaves alone what was asked for at or after before, if given.
func discardExports(ctx context.Context, tx pgx.Tx, accountID string, before *time.Time) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id = $1 FOR NO KEY UPDATE`, accountID); err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	if _, err := tx.Exec(ctx, `WITH gone AS (
			UPDATE account_export_requests SET status = CASE WHEN status = 'REQUESTED' THEN 'FAILED' ELSE status END,
				chunk_count = 0, expires_at = LEAST(expires_at, now())
			WHERE account_id = $1 AND (status = 'REQUESTED' OR chunk_count > 0)
				AND ($2::timestamptz IS NULL OR requested_at < $2) RETURNING id)
		DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM gone)`, accountID, before); err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	return nil
}

// discardBoundExports does the same for every account that holds or held a
// contributor identity whose erasure was asked for or has ended: an earlier
// holder's document has the prices of its own period, unless it was asked for
// after the release. The audit holds whole seconds. One order of accounts keeps
// two erasures from waiting for each other.
func discardBoundExports(ctx context.Context, tx pgx.Tx, contributorID string) error {
	type holder struct {
		Account string
		Before  *time.Time
	}
	rows, err := tx.Query(ctx, `SELECT account_id::text, CASE WHEN bool_or(holds) THEN NULL ELSE max(at) + interval '1 second' END
		FROM (SELECT account_id, true AS holds, NULL::timestamptz AS at FROM account_contributor_bindings WHERE contributor_id = $1
			UNION ALL SELECT account_id, false, occurred_at FROM account_binding_audit WHERE contributor_id = $1) h
		GROUP BY account_id ORDER BY account_id`, contributorID)
	if err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	holders, err := pgx.CollectRows(rows, pgx.RowToStructByPos[holder])
	if err != nil {
		return fmt.Errorf("discard account exports: %w", err)
	}
	for _, h := range holders {
		if err := discardExports(ctx, tx, h.Account, h.Before); err != nil {
			return err
		}
	}
	return nil
}
