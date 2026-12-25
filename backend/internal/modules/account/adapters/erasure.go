package adapters

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgtype"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/account"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/jackc/pgx/v5"
)

func (s *PGStore) ClaimErasure(ctx context.Context, nonce string, now int64) (application.ErasureClaim, bool, error) {
	n, err := mustUUID(nonce)
	if err != nil {
		return application.ErasureClaim{}, false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return application.ErasureClaim{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := account.New(tx)
	claimed, err := q.ClaimAccountErasure(ctx, account.ClaimAccountErasureParams{Nonce: n, At: stamp(now), LeaseUntil: stamp(now + 120)})
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErasureClaim{}, false, nil
	}
	if err != nil {
		return application.ErasureClaim{}, false, err
	}
	contributors, err := q.PendingAccountErasureContributor(ctx, account.PendingAccountErasureContributorParams{AccountID: claimed.AccountID, Nonce: nonce})
	if err != nil {
		return application.ErasureClaim{}, false, err
	}
	claim := application.ErasureClaim{AccountID: uuidString(claimed.AccountID), Nonce: nonce, RequestedAt: claimed.RequestedAt.Time}
	if len(contributors) > 0 {
		claim.ContributorID = contributors[0]
	}
	if err := tx.Commit(ctx); err != nil {
		return application.ErasureClaim{}, false, err
	}
	return claim, true, nil
}

func (s *PGStore) FinishErasure(ctx context.Context, claim application.ErasureClaim, success bool, now int64) error {
	id, err := mustUUID(claim.AccountID)
	if err != nil {
		return err
	}
	nonce, err := mustUUID(claim.Nonce)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := account.New(tx)
	if _, err := q.LockAccountErasureLease(ctx, account.LockAccountErasureLeaseParams{AccountID: id, Nonce: nonce, At: stamp(now)}); err != nil {
		return err
	}
	if (success || claim.ContributorErased) && claim.ContributorID != "" {
		if err := q.CompleteAccountErasureContributor(ctx, account.CompleteAccountErasureContributorParams{AccountID: id, ContributorID: claim.ContributorID, At: stamp(now)}); err != nil {
			return err
		}
	}
	next := now
	if !success {
		next += 60
	}
	if err := q.FinishAccountErasure(ctx, account.FinishAccountErasureParams{AccountID: id, Nonce: nonce, At: stamp(now), NextAt: stamp(next), Succeeded: success}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ErasedAccounts pages, by id, the accounts already deleted whose erasure has
// nothing left to run. An empty after starts at the first one.
func (s *PGStore) ErasedAccounts(ctx context.Context, after string, limit int) ([]string, error) {
	if after == "" {
		after = "00000000-0000-0000-0000-000000000000"
	}
	id, err := mustUUID(after)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := account.New(s.pool).ListErasedAccounts(ctx, account.ListErasedAccountsParams{AfterID: id, PageSize: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = uuidString(row)
	}
	return out, nil
}

// CompletedErasuresSince counts, of the given accounts, those with a deletion
// requested since the instant and already completed.
func (s *PGStore) CompletedErasuresSince(ctx context.Context, accountIDs []string, since time.Time) (int, error) {
	ids := make([]pgtype.UUID, len(accountIDs))
	for i, id := range accountIDs {
		parsed, err := mustUUID(id)
		if err != nil {
			return 0, err
		}
		ids[i] = parsed
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := account.New(s.pool).CountCompletedErasuresSince(ctx, account.CountCompletedErasuresSinceParams{AccountIds: ids, RuleSince: stamp(since.Unix())})
	return int(n), err
}

// OpenErasureRequests counts the deletions still running, how many of them
// were requested before ruleSince and when the oldest one was.
func (s *PGStore) OpenErasureRequests(ctx context.Context, ruleSince time.Time) (open, beforeRule int, oldest time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	row, err := account.New(s.pool).OpenErasureRequests(ctx, stamp(ruleSince.Unix()))
	if err != nil {
		return 0, 0, time.Time{}, err
	}
	return int(row.OpenRequests), int(row.BeforeRule), row.Oldest.Time, nil
}

// ForgetErasedIdentities removes the history of which account used the given
// erased identities, with the cloud devices that name both, and answers those
// it settled: an identity with a deletion still open, or ended at or after
// before, keeps everything. The caller answers for the erasure of each identity,
// whose holders the account export tells apart by this history while it is in
// use (B-BR-EXP-08).
func (s *PGStore) ForgetErasedIdentities(ctx context.Context, contributorIDs []string, before time.Time, batch int32) (settled []string, removed int64, err error) {
	if batch < 1 {
		return nil, 0, errors.New("account: invalid purge batch")
	}
	q, cutoff := account.New(s.pool), stamp(before.Unix())
	settled, err = q.SettledErasedIdentities(ctx, account.SettledErasedIdentitiesParams{ContributorIds: contributorIDs, Before: cutoff})
	if err != nil || len(settled) == 0 {
		return nil, 0, err
	}
	for _, purge := range []func() (int64, error){
		func() (int64, error) {
			return q.PurgeBindingHistory(ctx, account.PurgeBindingHistoryParams{ContributorIds: settled, BatchSize: batch})
		},
		func() (int64, error) {
			return q.PurgeErasedIdentityDevices(ctx, account.PurgeErasedIdentityDevicesParams{ContributorIds: settled, BatchSize: batch})
		},
	} {
		for {
			n, err := purge()
			if err != nil {
				return nil, removed, err
			}
			if removed += n; n < int64(batch) {
				break
			}
		}
	}
	n, err := q.PurgeErasureIntents(ctx, account.PurgeErasureIntentsParams{ContributorIds: settled, Before: cutoff})
	if err != nil {
		return nil, removed, err
	}
	return settled, removed + n, nil
}

// PurgeErasureRequests removes at most batch account deletions that ended since
// the rule and before the cutoff and have no identity left to forget. It
// reports how many and when the oldest of them ended.
func (s *PGStore) PurgeErasureRequests(ctx context.Context, ruleSince, before time.Time, batch int) (int64, time.Time, error) {
	row, err := account.New(s.pool).PurgeErasureRequests(ctx, account.PurgeErasureRequestsParams{
		RuleSince: stamp(ruleSince.Unix()), Before: stamp(before.Unix()), BatchSize: int32(batch)})
	return row.Purged, row.Oldest.Time, err
}
