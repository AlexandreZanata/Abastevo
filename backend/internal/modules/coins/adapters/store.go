// Package adapters persists Abastevo Coins in PostgreSQL.
//
// Lock order: the account row first, then the visit. A command of the driver
// takes the account with LockOwner, a decision of the team with LockAnyOwner,
// and the sweeps with SKIP LOCKED, so a busy account only waits for the next
// pass. Limits, balance and ledger sequence are read and written under that
// lock. RecordValidated runs while the caller holds the lock of one
// observation; nothing here locks an observation, so the order never inverts.
package adapters

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	qcoins "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/coins"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

const (
	commandTimeout = 5 * time.Second
	walletVisits   = 20
	ownStations    = 100
)

// Store implements the application port.
type Store struct {
	Pool    *pgxpool.Pool
	Premium app.Premium
}

// NewStore wires the pool and the Premium port.
func NewStore(pool *pgxpool.Pool, premium app.Premium) *Store {
	return &Store{Pool: pool, Premium: premium}
}

var _ app.Store = (*Store)(nil)

func uid(s string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(s)
	return id
}

func idText(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	s := hex.EncodeToString(id.Bytes[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

func stamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: !t.IsZero()}
}

func date(day time.Time) pgtype.Date { return pgtype.Date{Time: day, Valid: true} }
func text(s string) pgtype.Text      { return pgtype.Text{String: s, Valid: s != ""} }

func instant(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	at := t.UTC()
	return &at
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

// known passes the errors of the domain and hides every other one.
func known(err error) error {
	if err == nil {
		return nil
	}
	var refusal *app.ExchangeRefusal
	if errors.As(err, &refusal) {
		return err
	}
	for _, public := range []error{
		domain.ErrInvalid, domain.ErrUnauthorized, domain.ErrOff, domain.ErrDeviceInUse, domain.ErrTermsOutdated, domain.ErrNotJoined,
		domain.ErrConflict, domain.ErrNotFound, domain.ErrVisitClosed, domain.ErrOwnVisit, domain.ErrReviewNotReady,
	} {
		if errors.Is(err, public) {
			return public
		}
	}
	// The class of a database failure helps the operator and carries no data.
	var failure *pgconn.PgError
	if errors.As(err, &failure) {
		return fmt.Errorf("%w (sqlstate %s)", domain.ErrUnavailable, failure.Code)
	}
	return domain.ErrUnavailable
}

// owned runs a command of the driver: it authorizes the principal under the
// account lock and commits only when fn succeeds.
func (s *Store) owned(ctx context.Context, p app.Principal, signed bool, fn func(context.Context, pgx.Tx, *qcoins.Queries) error) error {
	if s == nil || s.Pool == nil || s.Premium == nil {
		return domain.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.ErrUnavailable
	}
	defer rollback(tx)
	q := qcoins.New(tx)
	if err := authorize(ctx, q, p, signed); err != nil {
		return known(err)
	}
	if err := fn(ctx, tx, q); err != nil {
		return known(err)
	}
	return known(tx.Commit(ctx))
}

// authorize proves the live account, its session and, for a signed command,
// the bound contributor and its active key. It leaves the account locked.
func authorize(ctx context.Context, q *qcoins.Queries, p app.Principal, signed bool) error {
	if !domain.ValidID(p.AccountID) || !domain.ValidID(p.FamilyID) {
		return domain.ErrUnauthorized
	}
	denied := func(err error) error {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrUnauthorized
		}
		return err
	}
	if _, err := q.LockOwner(ctx, uid(p.AccountID)); err != nil {
		return denied(err)
	}
	if _, err := q.LockSession(ctx, qcoins.LockSessionParams{FamilyID: uid(p.FamilyID), AccountID: uid(p.AccountID)}); err != nil {
		return denied(err)
	}
	if !signed {
		return nil
	}
	if !domain.ValidID(p.ContributorID) || !domain.ValidID(p.KeyID) {
		return domain.ErrUnauthorized
	}
	if _, err := q.LockBinding(ctx, qcoins.LockBindingParams{AccountID: uid(p.AccountID), ContributorID: p.ContributorID}); err != nil {
		return denied(err)
	}
	if _, err := q.LockSigningKey(ctx, qcoins.LockSigningKeyParams{KeyID: uid(p.KeyID), ContributorID: uid(p.ContributorID)}); err != nil {
		return denied(err)
	}
	return nil
}

func suspension(m qcoins.CoinAccount) domain.Suspension {
	return domain.Suspension{From: m.SuspendedAt.Time, Until: m.SuspendedUntil.Time, Reason: m.SuspensionReason.String}
}

func membership(m qcoins.CoinAccount, now time.Time) app.Membership {
	view := app.Membership{Joined: !m.LeftAt.Valid, TermsVersion: m.TermsVersion, ShowGuardian: m.ShowGuardian}
	if view.Joined {
		view.JoinedAt = instant(m.JoinedAt)
	}
	if held := suspension(m); held.InForce(now) {
		view.Suspended, view.SuspendedTill = true, optional(held.Until)
	}
	return view
}

// member reads the program row of an account. Without one the account never
// joined.
func member(ctx context.Context, q *qcoins.Queries, accountID string) (qcoins.CoinAccount, bool, error) {
	row, err := q.Member(ctx, uid(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return qcoins.CoinAccount{}, false, nil
	}
	return row, err == nil, err
}

func readMembership(ctx context.Context, q *qcoins.Queries, accountID string, now time.Time) (app.Membership, error) {
	row, found, err := member(ctx, q, accountID)
	if err != nil || !found {
		return app.Membership{}, err
	}
	return membership(row, now), nil
}

// addEntry changes the balance and writes its ledger entry together
// (B-BR-COIN-14). The caller holds the account lock.
func addEntry(ctx context.Context, q *qcoins.Queries, accountID string, entry qcoins.InsertLedgerEntryParams, now time.Time) (int, error) {
	balance, err := q.AddToBalance(ctx, qcoins.AddToBalanceParams{Coins: entry.Coins, Now: stamp(now), AccountID: uid(accountID)})
	if err != nil {
		return 0, err
	}
	entry.AccountID, entry.BalanceAfter, entry.CreatedAt = uid(accountID), balance, stamp(now)
	return int(balance), q.InsertLedgerEntry(ctx, entry)
}
