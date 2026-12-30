// Package adapters provides the Mercado Pro account ledger and Stripe boundary.
package adapters

import (
	"context"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/marketpro"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Live, Sales                                       bool
	PriceID, PortalConfigID, SecretKey, WebhookSecret string
}

type Service struct {
	pool   *pgxpool.Pool
	cfg    Config
	stripe provider
	now    func() time.Time
}

func New(pool *pgxpool.Pool, cfg Config) *Service {
	return &Service{pool: pool, cfg: cfg, stripe: newProvider(cfg), now: time.Now}
}

type Status struct {
	State         string `json:"state"`
	Active        bool   `json:"active"`
	Cancelling    bool   `json:"cancelling"`
	CanManage     bool   `json:"can_manage"`
	Start         string `json:"start"`
	End           string `json:"end"`
	FreeLimit     int    `json:"free_limit"`
	FreeUsed      int    `json:"free_used"`
	FreeRemaining int    `json:"free_remaining"`
	FreeRenewsAt  string `json:"free_renews_at"`
}

type account struct {
	order  db.MarketProOrder
	usage  db.SaveUsageParams
	status Status
}

func uuid(id string) (pgtype.UUID, error) {
	var v pgtype.UUID
	if v.Scan(id) != nil || !v.Valid || v.String() != id || v.Bytes == [16]byte{} {
		return v, domain.ErrConflict
	}
	return v, nil
}

func (s *Service) read(ctx context.Context, q *db.Queries, id pgtype.UUID) (a account, err error) {
	if _, err = q.LockOwner(ctx, id); err != nil {
		return a, err
	}
	now := s.now().UTC()
	usage, err := q.ReadUsage(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return a, err
	}
	renewal := domain.Renews(now)
	if !usage.RenewsAt.Time.Equal(renewal) {
		usage.Queries = [][]byte{}
		usage.RenewsAt = instant(renewal.Unix())
	}
	if minute := now.Unix() / 60; usage.BurstMinute != minute {
		usage.BurstMinute = minute
		usage.BurstCount = 0
	}
	usage.AccountID = id
	a.usage = db.SaveUsageParams(usage)
	a.status = Status{State: "free", FreeLimit: domain.FreeLimit, FreeUsed: len(usage.Queries),
		FreeRemaining: domain.FreeLimit - len(usage.Queries), FreeRenewsAt: renewal.Format(time.RFC3339)}
	if s.cfg.PriceID == "" {
		return a, nil
	}
	a.order, err = q.CurrentOrder(ctx, db.CurrentOrderParams{AccountID: id, Live: s.cfg.Live})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if a.order.Price != s.cfg.PriceID {
		return a, domain.ErrConflict
	}
	a.status.State = "pending"
	if !a.order.CustomerID.Valid {
		return a, nil
	}
	customer := s.digest(a.order.CustomerID.String)
	a.status.CanManage = true
	a.status.State = "processing"
	c, err := q.Contract(ctx, db.ContractParams{SubscriptionDigest: a.order.SubscriptionDigest, CustomerDigest: customer, Price: a.order.Price})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	a.status.State = c.State
	a.status.Cancelling = c.Cancelling
	t, err := q.PaidTerm(ctx, db.PaidTermParams{SubscriptionDigest: c.SubscriptionDigest, CustomerDigest: customer, Price: c.Price, InvoiceDigest: a.order.InvoiceDigest, AtTime: instant(now.Unix())})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return a, err
	}
	if t.StartsAt.Valid {
		a.status.Start = t.StartsAt.Time.UTC().Format(time.RFC3339)
		a.status.End = t.EndsAt.Time.UTC().Format(time.RFC3339)
	}
	a.status.Active = domain.Covered(c.State, t.StartsAt.Time, t.EndsAt.Time, t.Reversed, now)
	if !a.status.Active && c.State == "active" {
		a.status.State = "processing"
		if t.Reversed {
			a.status.State = "reversed"
		}
	}
	return a, nil
}

func (s *Service) owner(ctx context.Context, owner string, fn func(*db.Queries, account) error) error {
	id, err := uuid(owner)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		a, err := s.read(ctx, q, id)
		if err != nil {
			return err
		}
		return fn(q, a)
	})
}

func (s *Service) Status(ctx context.Context, owner string) (Status, error) {
	var status Status
	err := s.owner(ctx, owner, func(_ *db.Queries, a account) error { status = a.status; return nil })
	return status, err
}

// Analyze serializes account requests across replicas. render must only buffer
// an in-memory response, never call a provider or write to the network.
func (s *Service) Analyze(ctx context.Context, owner string, query []byte, render func() bool) error {
	var denied error
	err := s.owner(ctx, owner, func(q *db.Queries, a account) error {
		u := a.usage
		if u.BurstCount >= domain.Burst {
			return domain.ErrRate
		}
		u.BurstCount++
		denied = domain.Admit(a.status.Active, u.Queries, query)
		if denied == nil && render() && !a.status.Active && !domain.Repeated(u.Queries, query) {
			u.Queries = append(u.Queries, query)
		}
		return q.SaveUsage(ctx, u)
	})
	if err != nil {
		return err
	}
	return denied
}

const (
	checkoutLifetime      = time.Hour
	minimumStripeLifetime = 30 * time.Minute
	issuanceMargin        = time.Minute
)

func (s *Service) Checkout(ctx context.Context, owner string) (string, error) {
	if !s.cfg.Sales || s.cfg.SecretKey == "" {
		return "", domain.ErrConflict
	}
	var order db.MarketProOrder
	err := s.owner(ctx, owner, func(q *db.Queries, a account) error {
		order = a.order
		if order.ID.Valid {
			if a.status.Active {
				return domain.ErrConflict
			}
			switch a.status.State {
			case "pending":
				// Keep an issued Stripe session through its original deadline. A
				// timeout alone never proves that an issued session was abandoned.
				deadline := order.ReservedAt.Time.Add(checkoutLifetime)
				if order.SessionDigest != nil {
					if s.now().Before(deadline) {
						return nil
					}
					return domain.ErrConflict
				}
				// No link has been released. A new creation needs at least 30
				// minutes remaining, plus time for transit and timestamp rounding.
				if s.now().Before(deadline.Add(-minimumStripeLifetime - issuanceMargin)) {
					return nil
				}
			case "cancelled":
				// Paid coverage has already ended.
			default:
				return domain.ErrConflict
			}
			if err := q.Archive(ctx, order.ID); err != nil {
				return err
			}
		}
		var err error
		order, err = q.Reserve(ctx, db.ReserveParams{AccountID: a.usage.AccountID, Live: s.cfg.Live, Price: s.cfg.PriceID})
		return err
	})
	if err != nil {
		return "", err
	}
	// Outside the lock, all retries share the exact Stripe request and key.
	id, url, err := s.stripe.checkout(ctx, order.ID.String(), order.ReservedAt.Time.Add(checkoutLifetime).Unix())
	if err != nil {
		return "", err
	}
	n, err := db.New(s.pool).IssueSession(ctx, db.IssueSessionParams{ID: order.ID, SessionDigest: s.digest(id)})
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", domain.ErrConflict
	}
	return url, nil
}

func (s *Service) Portal(ctx context.Context, owner string) (string, error) {
	var customer string
	err := s.owner(ctx, owner, func(_ *db.Queries, a account) error {
		if !a.status.CanManage || !ref(a.order.CustomerID.String, "cus_") {
			return domain.ErrConflict
		}
		customer = a.order.CustomerID.String
		return nil
	})
	if err != nil {
		return "", err
	}
	return s.stripe.portal(ctx, customer)
}

func (s *Service) Close(ctx context.Context, owner string) error {
	id, err := uuid(owner)
	if err != nil {
		return err
	}
	open, err := db.New(s.pool).HasRenewal(ctx, id)
	if err != nil {
		return err
	}
	if open {
		return domain.ErrConflict
	}
	return nil
}
