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
	return lockConsentRow(ctx, tx, accountID)
}

// Owner-local lock order is shared by commands, projections, gaps, reads and
// erasure: the account, then the consent row. Creating the row references the
// account, so taking it first deadlocks with a write holding the account.
// A deleted account has no row to share and no writer to race. With the consent
// row in place nothing is created, so a read waits only for ledger work.
func lockLedgerOwner(ctx context.Context, tx pgx.Tx, accountID string) error {
	if _, err := q.New(tx).LockLedgerOwner(ctx, uid(accountID)); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return errUnavailable()
	}
	if _, err := q.New(tx).LockLiveAccount(ctx, uid(accountID)); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return errUnavailable()
	}
	return lockConsentRow(ctx, tx, accountID)
}

func lockConsentRow(ctx context.Context, tx pgx.Tx, accountID string) error {
	query := q.New(tx)
	if err := query.EnsureLedgerConsent(ctx, uid(accountID)); err != nil {
		return errUnavailable()
	}
	if _, err := query.LockLedgerOwner(ctx, uid(accountID)); err != nil {
		return errUnavailable()
	}
	return nil
}
