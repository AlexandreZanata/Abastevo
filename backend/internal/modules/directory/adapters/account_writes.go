package adapters

import (
	"context"

	"github.com/jackc/pgx/v5"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
)

// transactional is a pool, or a transaction that belongs to one caller.
type transactional interface {
	directory.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// inAccount runs work in one transaction. Work of the same kind for the same
// account waits, so a count and the row that it allows stay together.
func inAccount(ctx context.Context, db transactional, kind, accountID string, work func(pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := directory.New(tx).LockAccountWrites(ctx, kind+":"+accountID); err != nil {
		return err
	}
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
