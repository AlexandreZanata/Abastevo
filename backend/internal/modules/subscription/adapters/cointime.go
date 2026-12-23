package adapters

import (
	"context"
	"errors"
	"time"

	qsub "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/subscription"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
)

// Premium time bought with coins (B-BR-COIN-16). These methods are the port
// of the coins module: each joins the caller's transaction, so that the
// ledger entry and the time commit together.

// lockCoinOwner takes the owner's account row lock again. The caller already
// holds it; this keeps the serialization true for any other caller.
func lockCoinOwner(ctx context.Context, q *qsub.Queries, accountID string) error {
	if !domain.ValidID(accountID) {
		return domain.ErrInvalid
	}
	if _, err := q.LockOwner(ctx, uid(accountID)); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnauthorized
	} else if err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

// CoinValidUntil reads the coin-earned end inside the caller's transaction;
// zero when there is none.
func (s *Store) CoinValidUntil(ctx context.Context, tx pgx.Tx, accountID string) (time.Time, error) {
	until, err := qsub.New(tx).CoinBalance(ctx, uid(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil || !until.Valid {
		return time.Time{}, err
	}
	return until.Time.UTC(), nil
}

// OtherPremiumActive reports whether a store, the web, the team or ads give
// the account Premium now. A store purchase counts until its end even when its
// proof is stale. Coin time does not count, because it is added to.
func (s *Store) OtherPremiumActive(ctx context.Context, tx pgx.Tx, accountID string, now time.Time) (bool, error) {
	q := qsub.New(tx)
	if err := lockCoinOwner(ctx, q, accountID); err != nil {
		return false, err
	}
	store, err := q.HasStorePremium(ctx, qsub.HasStorePremiumParams{AccountID: uid(accountID), Now: stamp(now)})
	if err != nil {
		return false, domain.ErrUnavailable
	}
	if store {
		return true, nil
	}
	ads, err := q.AdBalance(ctx, uid(accountID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrUnavailable
	}
	if ads.Valid && ads.Time.After(now) {
		return true, nil
	}
	web, _, err := webGrants(ctx, tx, accountID, now)
	if err != nil {
		return false, domain.ErrUnavailable
	}
	if len(web) > 0 {
		return true, nil
	}
	admin, _, _, err := adminGrants(ctx, tx, accountID, now)
	if err != nil {
		return false, domain.ErrUnavailable
	}
	return len(admin) > 0, nil
}

// ExtendCoinTime adds duration to the coin-earned end of the account and
// returns the new end. It refuses with ErrCoinBank when the end would lie more
// than bank ahead. The caller owns the operation ID that makes it happen once.
func (s *Store) ExtendCoinTime(ctx context.Context, tx pgx.Tx, accountID string, duration, bank time.Duration, now time.Time) (time.Time, error) {
	q := qsub.New(tx)
	if err := lockCoinOwner(ctx, q, accountID); err != nil {
		return time.Time{}, err
	}
	current, err := s.CoinValidUntil(ctx, tx, accountID)
	if err != nil {
		return time.Time{}, domain.ErrUnavailable
	}
	// PostgreSQL stores microseconds; the returned end is the stored one.
	end, err := domain.ExtendCoinEnd(current, now.Truncate(time.Microsecond), duration, bank)
	if err != nil {
		return time.Time{}, err
	}
	if err := q.SaveCoinBalance(ctx, qsub.SaveCoinBalanceParams{AccountID: uid(accountID), ValidUntil: stamp(end), Now: stamp(now)}); err != nil {
		return time.Time{}, domain.ErrUnavailable
	}
	return end, nil
}
