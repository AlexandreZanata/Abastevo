package adapters

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

const (
	recoveryAddressKey = "hashtextextended('recovery-email:' || $1, 0)"
	// The owner of an address needs it for some milliseconds, so this leaves
	// room for a line of honest repeated taps.
	addressWait     = 3 * time.Second
	addressPause    = 10 * time.Millisecond
	addressPauseMax = 160 * time.Millisecond
)

// lockRecoveryAddress waits inside a transaction that has other locks already.
func lockRecoveryAddress(ctx context.Context, tx pgx.Tx, addressHash string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock("+recoveryAddressKey+")", addressHash)
	return err
}

// beginForAddress starts a transaction that owns a recovery address. Requests
// for one address go one after the other, and anybody can send many of them,
// so a request waits without a connection: the API has few, and the other
// routes need them. A request that gives up has checked and changed nothing.
func (s *PGStore) beginForAddress(ctx context.Context, addressHash string) (pgx.Tx, error) {
	deadline := time.Now().Add(addressWait)
	for pause := addressPause; ; pause = min(2*pause, addressPauseMax) {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		var owned bool
		err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock("+recoveryAddressKey+")", addressHash).Scan(&owned)
		if err == nil && owned {
			return tx, nil
		}
		_ = tx.Rollback(ctx)
		if err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, domain.ErrAddressBusy
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pause/2 + rand.N(pause)):
		}
	}
}
