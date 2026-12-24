package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/ledger"
	"github.com/jackc/pgx/v5"
)

// lockActiveLedgerOwner is the lock of every write that adds ledger content: it
// shares the account row first, so a committed deletion refuses the write and
// the erasure that follows leaves nothing behind (B-BR-PR12a). Callers run the
// entitlement check, which holds that row for update, before this.
func lockActiveLedgerOwner(ctx context.Context, tx pgx.Tx, accountID string) error {
	if _, err := q.New(tx).LockLiveAccount(ctx, uid(accountID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errDenied()
		}
		return errUnavailable()
	}
	return lockLedgerOwner(ctx, tx, accountID)
}

// Owner-local lock order is shared by commands, projections, gaps and erasure.
func lockLedgerOwner(ctx context.Context, tx pgx.Tx, accountID string) error {
	query := q.New(tx)
	if err := query.EnsureLedgerConsent(ctx, uid(accountID)); err != nil {
		return errUnavailable()
	}
	if _, err := query.LockLedgerOwner(ctx, uid(accountID)); err != nil {
		return errUnavailable()
	}
	return nil
}
