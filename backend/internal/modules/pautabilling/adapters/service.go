// Package adapters binds the Pauta access policy to the application account,
// Stripe Payment Links and the transactional billing ledger.
package adapters

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pautabilling"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const checkoutPrefix = "pauta_"

type Config struct {
	WebhookSecret, PriceID, PaymentLinkID, PaymentLinkURL, PortalURL string
	Live, Sales                                                      bool
}

// Affiliate joins billing transactions. A callback failure must roll back
// both the grant and its event receipt, so Stripe can retry safely.
type Affiliate interface {
	Capture(context.Context, pgx.Tx, string, string, string, string) error
	VerifyPending(context.Context, pgx.Tx, string, string, string) error
	Settle(context.Context, pgx.Tx, string, string, string, int64) error
	Reverse(context.Context, pgx.Tx, string, int64) error
}

type Status = domain.Status

type Service struct {
	pool      *pgxpool.Pool
	cfg       Config
	affiliate Affiliate
}

var (
	ErrConflict    = errors.New("pauta: checkout unavailable for this subscription")
	ErrUnavailable = errors.New("pauta: billing unavailable")
)

func New(pool *pgxpool.Pool, cfg Config, affiliate Affiliate) (*Service, error) {
	if pool == nil || !strings.HasPrefix(cfg.WebhookSecret, "whsec_") || len(cfg.WebhookSecret) < 20 ||
		!ref(cfg.PaymentLinkID, "plink_") || !ref(cfg.PriceID, "price_") ||
		!hosted(cfg.PaymentLinkURL, "buy.stripe.com", "/", cfg.Live) ||
		!hosted(cfg.PortalURL, "billing.stripe.com", "/p/login/", cfg.Live) {
		return nil, ErrUnavailable
	}
	return &Service{pool: pool, cfg: cfg, affiliate: affiliate}, nil
}

func ref(id, prefix string) bool {
	if !strings.HasPrefix(id, prefix) || len(id) <= len(prefix) || len(id) > 255 {
		return false
	}
	for _, r := range id[len(prefix):] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
			return false
		}
	}
	return true
}

func hosted(raw, host, path string, live bool) bool {
	u, err := url.Parse(raw)
	return err == nil && raw == "https://"+host+u.Path && ref(u.Path, path) &&
		strings.HasPrefix(u.Path, path+"test_") != live
}

func uuid(id string) (pgtype.UUID, error) {
	var v pgtype.UUID
	if v.Scan(id) != nil || !v.Valid || v.String() != id || v.Bytes == [16]byte{} {
		return v, ErrUnavailable
	}
	return v, nil
}

func (s *Service) owner(ctx context.Context, tx pgx.Tx, accountID string) (db.PautaCheckout, error) {
	id, err := uuid(accountID)
	if err != nil {
		return db.PautaCheckout{}, err
	}
	q := db.New(tx)
	if _, err = q.LockPautaOwner(ctx, id); err != nil {
		return db.PautaCheckout{}, ErrUnavailable
	}
	c, err := q.CurrentCheckout(ctx, db.CurrentCheckoutParams{AccountID: id, Live: s.cfg.Live})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.PautaCheckout{AccountID: id}, nil
	}
	if err != nil {
		return db.PautaCheckout{}, ErrUnavailable
	}
	return c, nil
}

func status(ctx context.Context, q *db.Queries, c db.PautaCheckout) (Status, error) {
	if !c.ID.Valid {
		return Status{State: "none"}, nil
	}
	if len(c.SubscriptionDigest) == 0 {
		return Status{State: "pending"}, nil
	}
	contract, err := q.GetContract(ctx, db.GetContractParams{SubscriptionDigest: c.SubscriptionDigest, CustomerDigest: c.CustomerDigest, Price: c.Price})
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{State: "processing", CanManage: true}, nil
	}
	if err != nil {
		return Status{}, ErrUnavailable
	}
	t, err := q.LatestPaidTerm(ctx, c.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Status{}, ErrUnavailable
	}
	return domain.Access(contract.State, true, contract.Cancelling, t.StartsAt.Time.UTC(), t.EndsAt.Time.UTC(), t.Refunded, time.Now().UTC()), nil
}

// LockedStatus serializes paid editor writes against checkout replacement,
// incoming payments and refunds until the caller commits the transaction.
func (s *Service) LockedStatus(ctx context.Context, tx pgx.Tx, accountID string) (Status, error) {
	c, err := s.owner(ctx, tx, accountID)
	if err != nil {
		return Status{}, err
	}
	return status(ctx, db.New(tx), c)
}

func (s *Service) Status(ctx context.Context, accountID string) (Status, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Status{}, ErrUnavailable
	}
	defer tx.Rollback(ctx)
	return s.LockedStatus(ctx, tx, accountID)
}

// A reference belongs to one authenticated account and immutable attribution.
// Reopening the link neither rotates the reference nor rewrites its owner.
func (s *Service) Checkout(ctx context.Context, accountID, code, cookie string) (string, error) {
	if !s.cfg.Sales {
		return "", ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", ErrUnavailable
	}
	defer tx.Rollback(ctx)
	c, err := s.owner(ctx, tx, accountID)
	if err != nil {
		return "", err
	}
	q := db.New(tx)
	if c.ID.Valid {
		v, err := status(ctx, q, c)
		if err != nil {
			return "", err
		}
		if v.Active {
			return "", ErrConflict
		}
		switch v.State {
		case "pending":
			if c.PaymentLink != s.cfg.PaymentLinkID || c.Price != s.cfg.PriceID {
				return "", ErrConflict
			}
			if code != "" && s.affiliate != nil {
				if err = s.affiliate.VerifyPending(ctx, tx, accountID, c.ID.String(), code); err != nil {
					return "", err
				}
			}
			return s.url(c), nil
		case "cancelled":
			// A cancellation webhook can beat the first receipt. A replacement
			// must not displace access that is still being reconciled.
			if v.Start.IsZero() {
				return "", ErrConflict
			}
			if q.ArchiveCheckout(ctx, c.ID) != nil {
				return "", ErrUnavailable
			}
		default:
			return "", ErrConflict
		}
	}
	c, err = q.ReserveCheckout(ctx, db.ReserveCheckoutParams{AccountID: c.AccountID, Live: s.cfg.Live, Price: s.cfg.PriceID, PaymentLink: s.cfg.PaymentLinkID})
	if err != nil {
		return "", ErrUnavailable
	}
	if s.affiliate != nil {
		if err = s.affiliate.Capture(ctx, tx, accountID, c.ID.String(), code, cookie); err != nil {
			return "", err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return "", ErrUnavailable
	}
	return s.url(c), nil
}

// The merchant is shared with services that recognize bare UUIDs. Never
// issue or accept an unscoped checkout reference, even for an existing ID.
func checkoutReference(raw string) (pgtype.UUID, error) {
	id, ok := strings.CutPrefix(raw, checkoutPrefix)
	if !ok {
		return pgtype.UUID{}, ErrConflict
	}
	parsed, err := uuid(id)
	if err != nil {
		return pgtype.UUID{}, ErrConflict
	}
	return parsed, nil
}

func (s *Service) url(c db.PautaCheckout) string {
	return s.cfg.PaymentLinkURL + "?client_reference_id=" + checkoutPrefix + c.ID.String()
}

func (s *Service) Portal(ctx context.Context, accountID string) (string, error) {
	v, err := s.Status(ctx, accountID)
	if err != nil {
		return "", err
	}
	if !v.CanManage {
		return "", ErrConflict
	}
	return s.cfg.PortalURL, nil
}

// Without a Stripe API key the cardholder cancels renewal in Stripe's portal.
// Do not acknowledge a cancellation or lose the exit while renewal is enabled.
func (s *Service) Close(ctx context.Context, accountID string) error {
	v, err := s.Status(ctx, accountID)
	if err != nil {
		return err
	}
	if v.CanManage && !v.Cancelling && v.State != "cancelled" {
		return ErrConflict
	}
	return nil
}
