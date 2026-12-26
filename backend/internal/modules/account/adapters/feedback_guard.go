package adapters

import (
	"context"
	"errors"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/account"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/jackc/pgx/v5"
)

// RequireFeedbackSessionTx retains account and family locks across the
// write and replay. Check expiration after any lock wait. A company login
// never authorizes a queued personal command.
func (s *PGStore) RequireFeedbackSessionTx(ctx context.Context, tx pgx.Tx, owner, family, token string, hasher domain.CodeHasher) error {
	oid, err := mustUUID(owner)
	if err != nil || tx == nil || hasher == nil {
		return domain.ErrCodeUnknown
	}
	fid, err := mustUUID(family)
	if err != nil {
		return domain.ErrCodeUnknown
	}
	q := account.New(tx)
	a, err := q.LockQualityAccount(ctx, oid)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrCodeUnknown
	}
	if err != nil {
		return err
	}
	if a.Status != domain.StatusActive {
		return domain.ErrAccountSuspended
	}
	f, err := q.LockFamily(ctx, fid)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrCodeUnknown
	}
	if err != nil {
		return err
	}
	if f.AccountID != oid || f.Purpose != string(domain.SessionPurposeStandard) || f.RevokedAt.Valid || !f.AccessExpires.Valid || !time.Now().Before(f.AccessExpires.Time) || !hasher.Equal(f.AccessHash, f.AccessSalt, token) {
		return domain.ErrCodeUnknown
	}
	return nil
}
