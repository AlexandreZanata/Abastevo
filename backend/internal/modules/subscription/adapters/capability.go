package adapters

import (
	"context"
	"errors"
	qsub "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/subscription"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
	"slices"
	"time"
)

// RequireCapability joins the caller's transaction; composition must also
// require configured payment ports. No client flag is accepted.
func (s *Store) RequireCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	q := qsub.New(tx)
	if err := s.authorize(ctx, q, app.Principal{AccountID: owner}, false, false); err != nil {
		return err
	}
	row, err := q.ReadStatus(ctx, uid(owner))
	playCapabilities := []string{}
	if err == nil {
		playCapabilities = domain.Evaluate(snapshot(row), time.Now(), true).Capabilities
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnavailable
	}
	if slices.Contains(playCapabilities, capability) {
		return nil
	}
	capabilities, _, err := webGrants(ctx, tx, owner, time.Now())
	if err != nil {
		return domain.ErrUnavailable
	}
	if slices.Contains(capabilities, capability) {
		return nil
	}
	return s.ownGrant(ctx, tx, owner, capability)
}

// RequireOwnGrant is the check used while payment ports are not configured:
// only what the server itself gave unlocks, which is an admin grant (ENT-10) or
// time earned with ads or coins (B-BR-COIN-16). Play and web payment rows
// unlock nothing in that state, as before.
func (s *Store) RequireOwnGrant(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	if err := s.authorize(ctx, qsub.New(tx), app.Principal{AccountID: owner}, false, false); err != nil {
		return err
	}
	return s.ownGrant(ctx, tx, owner, capability)
}

func (s *Store) ownGrant(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	if slices.Contains(domain.PremiumCapabilities(), capability) {
		adUntil, err := adValidUntil(ctx, tx, owner)
		if err != nil {
			return domain.ErrUnavailable
		}
		coinUntil, err := s.CoinValidUntil(ctx, tx, owner)
		if err != nil {
			return domain.ErrUnavailable
		}
		if now := time.Now(); now.Before(adUntil) || now.Before(coinUntil) {
			return nil
		}
	}
	adminCapabilities, _, _, err := adminGrants(ctx, tx, owner, time.Now())
	if err != nil {
		return domain.ErrUnavailable
	}
	if !slices.Contains(adminCapabilities, capability) {
		return domain.ErrDenied
	}
	return nil
}
