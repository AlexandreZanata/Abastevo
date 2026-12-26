package adapters

import (
	"context"

	"github.com/jackc/pgx/v5"

	stationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
)

// Transactions implements application.Transactions.
type Transactions struct {
	Pool interface {
		Begin(ctx context.Context) (pgx.Tx, error)
	}
}

func (t Transactions) LockedClaim(ctx context.Context, claimID string, work func(application.ClaimStore, application.ProofStore, application.ClaimRow) error) error {
	id, err := mustUUID(claimID)
	if err != nil {
		return application.ErrClaimNotFound
	}
	return t.run(ctx, func(q *stationprofile.Queries) error {
		claim, err := q.LockClaim(ctx, id)
		if isNoRows(err) {
			return application.ErrClaimNotFound
		}
		if err != nil {
			return err
		}
		return work(ClaimStore{Q: q}, ProofStore{Q: q}, mapClaimRow(claim))
	})
}

func (t Transactions) LockedAccount(ctx context.Context, accountID string, work func(application.ClaimStore, application.ProofStore) error) error {
	return t.run(ctx, func(q *stationprofile.Queries) error {
		if err := q.LockAccountRequests(ctx, "station-claim:"+accountID); err != nil {
			return err
		}
		return work(ClaimStore{Q: q}, ProofStore{Q: q})
	})
}

func (t Transactions) run(ctx context.Context, work func(*stationprofile.Queries) error) error {
	tx, err := t.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := work(stationprofile.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
