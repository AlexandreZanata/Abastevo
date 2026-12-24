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
	if err := s.authorize(ctx, qsub.New(tx), app.Principal{AccountID: owner}, false, false); err != nil {
		return err
	}
	return grantedCapability(ctx, tx, owner, capability)
}

// PeekCapability is RequireCapability without the account lock, for a job that
// only decides whether to read. A write still has to require the capability.
func (s *Store) PeekCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	if err := activeAccount(ctx, tx, owner); err != nil {
		return err
	}
	return grantedCapability(ctx, tx, owner, capability)
}

// PeekAdminCapability is RequireAdminCapability without the account lock.
func (s *Store) PeekAdminCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	if err := activeAccount(ctx, tx, owner); err != nil {
		return err
	}
	return adminCapability(ctx, tx, owner, capability)
}

func activeAccount(ctx context.Context, tx pgx.Tx, owner string) error {
	if !domain.ValidID(owner) {
		return domain.ErrUnauthorized
	}
	_, err := qsub.New(tx).ActiveOwner(ctx, uid(owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

func grantedCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	q := qsub.New(tx)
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
	adUntil, err := adValidUntil(ctx, tx, owner)
	if err != nil {
		return domain.ErrUnavailable
	}
	if time.Now().Before(adUntil) && slices.Contains(domain.PremiumCapabilities(), capability) {
		return nil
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

// RequireAdminCapability is the check used while payment ports are not
// configured: only admin grants unlock (ENT-10). Play and web payment rows
// keep the pre-existing behavior of unlocking nothing in that state.
func (s *Store) RequireAdminCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	if err := s.authorize(ctx, qsub.New(tx), app.Principal{AccountID: owner}, false, false); err != nil {
		return err
	}
	return adminCapability(ctx, tx, owner, capability)
}

func adminCapability(ctx context.Context, tx pgx.Tx, owner, capability string) error {
	adminCapabilities, _, _, err := adminGrants(ctx, tx, owner, time.Now())
	if err != nil {
		return domain.ErrUnavailable
	}
	if !slices.Contains(adminCapabilities, capability) {
		return domain.ErrDenied
	}
	return nil
}
