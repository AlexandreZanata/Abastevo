// Package adapters persists public proposals with no buyer or owner information
// in the public projection. The billing lock lasts until publication commits.
package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/revendasbilling"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/domain"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalid  = errors.New("revendas: invalid request")
	ErrInactive = errors.New("revendas: subscription required")
	ErrBrand    = errors.New("revendas: brand already selected")
	ErrMissing  = errors.New("revendas: link unavailable")
)

type Entitlements interface {
	LockedStatus(context.Context, pgx.Tx, string) (plan.Status, error)
}
type Store struct {
	Pool    *pgxpool.Pool
	Live    bool
	Billing Entitlements
}

type Proposal struct {
	ID         string          `json:"id"`
	URL        string          `json:"url"`
	Brand      string          `json:"brand"`
	Comparison json.RawMessage `json:"comparison"`
	Created    time.Time       `json:"created_at"`
	Expires    time.Time       `json:"expires_at"`
}

func project(row q.PublicProposalRow) Proposal {
	id := row.ID.String()
	return Proposal{id, "https://abastevo.com.br/revendas/?p=" + id, row.Brand, row.Comparison, row.CreatedAt.Time.UTC(), row.ExpiresAt.Time.UTC()}
}

type Dashboard struct {
	Subscription plan.Status
	Brand        string
	Proposals    []Proposal
}

func parse(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if id.Scan(raw) != nil || !id.Valid || id.String() != raw || id.Bytes == [16]byte{} {
		return pgtype.UUID{}, ErrInvalid
	}
	return id, nil
}

func (s Store) Read(ctx context.Context, id string) (Proposal, error) {
	key, err := parse(id)
	if err != nil {
		return Proposal{}, ErrMissing
	}
	row, err := q.New(s.Pool).PublicProposal(ctx, q.PublicProposalParams{ID: key, Live: s.Live})
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrMissing
	}
	if err != nil {
		return Proposal{}, err
	}
	return project(row), nil
}

func (s Store) Status(ctx context.Context, owner string) (Dashboard, error) {
	dash := Dashboard{Subscription: plan.Status{State: "none"}, Proposals: []Proposal{}}
	id, err := parse(owner)
	if err != nil {
		return Dashboard{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	defer tx.Rollback(ctx)
	queries := q.New(tx)
	if s.Billing != nil {
		dash.Subscription, err = s.Billing.LockedStatus(ctx, tx, owner)
		if err != nil {
			return Dashboard{}, err
		}
		if dash.Subscription.Active {
			dash.Brand, err = queries.CurrentBrand(ctx, q.CurrentBrandParams{AccountID: id, Live: s.Live, StartsAt: instant(dash.Subscription.Start)})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return Dashboard{}, err
			}
		}
	}
	list, err := queries.RecentProposals(ctx, q.RecentProposalsParams{AccountID: id, Live: s.Live})
	if err != nil {
		return Dashboard{}, err
	}
	for _, row := range list {
		dash.Proposals = append(dash.Proposals, project(q.PublicProposalRow(row)))
	}
	return dash, nil
}

func instant(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func (s Store) Publish(ctx context.Context, owner string, v d.Draft) (Proposal, error) {
	if !v.Valid() {
		return Proposal{}, ErrInvalid
	}
	if s.Billing == nil {
		return Proposal{}, ErrInactive
	}
	account, err := parse(owner)
	if err != nil {
		return Proposal{}, err
	}
	payload, err := json.Marshal(v.Comparison)
	if err != nil {
		return Proposal{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback(ctx)
	status, err := s.Billing.LockedStatus(ctx, tx, owner)
	if err != nil {
		return Proposal{}, err
	}
	if !status.Active {
		return Proposal{}, ErrInactive
	}
	queries := q.New(tx)
	start := instant(status.Start)
	n, err := queries.SetBrand(ctx, q.SetBrandParams{AccountID: account, Live: s.Live, StartsAt: start, Brand: v.Brand})
	if err != nil {
		return Proposal{}, err
	}
	if n != 1 {
		return Proposal{}, ErrBrand
	}
	row, err := queries.CreateProposal(ctx, q.CreateProposalParams{AccountID: account, Live: s.Live, StartsAt: start, Comparison: payload})
	if err != nil {
		return Proposal{}, err
	}
	if !row.CreatedAt.Time.Before(status.End) {
		return Proposal{}, ErrInactive
	}
	if err := tx.Commit(ctx); err != nil {
		return Proposal{}, err
	}
	return project(q.PublicProposalRow{ID: row.ID, Brand: v.Brand, Comparison: row.Comparison, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt}), nil
}

func (s Store) Revoke(ctx context.Context, owner, id string) error {
	account, err := parse(owner)
	if err != nil {
		return err
	}
	key, err := parse(id)
	if err != nil {
		return err
	}
	return q.New(s.Pool).RemoveProposal(ctx, q.RemoveProposalParams{AccountID: account, ID: key, Live: s.Live})
}

// PurgeExpired runs under the existing retention sweep. Public reads already
// deny expired links even if a worker is unavailable or the queue is behind.
func (s Store) PurgeExpired(ctx context.Context) error {
	qx := q.New(s.Pool)
	if err := qx.PurgeExpired(ctx); err != nil {
		return errors.New("revendas: proposal cleanup unavailable")
	}
	if err := qx.PurgeUnusedBrands(ctx); err != nil {
		return errors.New("revendas: brand cleanup unavailable")
	}
	return nil
}
