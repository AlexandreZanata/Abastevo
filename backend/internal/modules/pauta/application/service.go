// Package application coordinates Pauta's survey and subscription ports.
package application

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/jackc/pgx/v5"
)

type Billing interface {
	LockedStatus(context.Context, pgx.Tx, string) (billing.Status, error)
	Checkout(context.Context, string, string, string) (string, error)
	Portal(context.Context, string) (string, error)
}
type Selection struct {
	Brand  string
	Cities []string
}
type Store interface {
	InTransaction(context.Context, func(pgx.Tx) error) error
	Samples(context.Context, pgx.Tx, string) ([]domain.City, error)
	Read(context.Context, pgx.Tx, string, time.Time) (Selection, error)
	Claim(context.Context, pgx.Tx, string, time.Time, domain.Edition) error
}
type Service struct {
	Store      Store
	Billing    Billing
	Sales      bool
	Affiliates bool
	Now        func() time.Time

	mu      sync.Mutex
	catalog []domain.City
	expires time.Time
	loading chan struct{} // Closed when the query in flight ends.
	failure error
	retry   time.Time
}

// The public preview keeps one reading of the survey for catalogLife. While a
// new one is read, or for catalogGrace when that fails, readers get the last
// good one. A failure is remembered for catalogRetry, so a database in trouble
// gets one query, not one from each reader.
const (
	catalogLife  = time.Minute
	catalogRetry = 5 * time.Second
	catalogGrace = 5 * time.Minute
)

// The weekly press routine allows at most two weeks of delay.
func (s *Service) current(c domain.City) bool {
	end, err := time.Parse(time.DateOnly, c.End)
	day := s.Now().UTC().Add(-3 * time.Hour).Truncate(24 * time.Hour)
	return err == nil && c.Valid() && !day.After(end.AddDate(0, 0, 14)) && !day.Before(end.AddDate(0, 0, -6))
}

// Catalog serves public previews only. Never use it to generate an edition.
func (s *Service) Catalog(ctx context.Context) ([]domain.City, error) {
	for {
		s.mu.Lock()
		now, cities, failure, loading := s.Now(), s.catalog, s.failure, s.loading
		lastGood := now.Before(s.expires.Add(catalogGrace))
		failed := now.Before(s.retry)
		switch {
		case now.Before(s.expires), lastGood && (failed || loading != nil):
			s.mu.Unlock()
			return s.offered(cities), nil
		case failed:
			s.mu.Unlock()
			return nil, failure
		case loading == nil:
			s.loading = make(chan struct{})
			s.mu.Unlock()
			s.refresh(ctx)
		default:
			s.mu.Unlock()
			select {
			case <-loading:
			case <-ctx.Done():
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}

// offered applies the two weeks on every call: a list kept over midnight, or
// through a failure, must not offer an edition that is past them.
func (s *Service) offered(cities []domain.City) []domain.City {
	list := []domain.City{}
	for _, c := range cities {
		if s.current(c) {
			list = append(list, c)
		}
	}
	return list
}

func (s *Service) refresh(ctx context.Context) {
	var cities []domain.City
	err := ErrUnavailable // What a panic in the query leaves behind.
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		close(s.loading)
		s.loading = nil
		switch {
		case err == nil:
			s.catalog, s.expires = cities, s.Now().Add(catalogLife)
		case !errors.Is(ctx.Err(), context.Canceled): // A reader who left is no failure.
			s.failure, s.retry = err, s.Now().Add(catalogRetry)
		}
	}()
	err = s.Store.InTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		cities, err = s.Store.Samples(ctx, tx, "")
		return err
	})
}

func (s *Service) Status(ctx context.Context, id string) (billing.Status, Selection, error) {
	st := billing.Status{State: "none"}
	sel := Selection{Cities: []string{}}
	if s.Billing == nil {
		return st, sel, nil
	}
	err := s.Store.InTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		st, err = s.Billing.LockedStatus(ctx, tx, id)
		if err != nil || !st.Active {
			return err
		}
		sel, err = s.Store.Read(ctx, tx, id, st.Start)
		return err
	})
	return st, sel, err
}

var ErrUnavailable = errors.New("pauta unavailable")

func (s *Service) Checkout(ctx context.Context, id, code, cookie string) (string, error) {
	if !s.Sales || s.Billing == nil {
		return "", ErrUnavailable
	}
	list, err := s.Catalog(ctx)
	if err != nil || len(list) == 0 {
		return "", ErrUnavailable
	}
	return s.Billing.Checkout(ctx, id, code, cookie)
}
func (s *Service) Portal(ctx context.Context, id string) (string, error) {
	if s.Billing == nil {
		return "", ErrUnavailable
	}
	return s.Billing.Portal(ctx, id)
}

type Request struct {
	City     string `json:"city"`
	Revision string `json:"revision"`
	Brand    string `json:"brand"`
	Liters   int    `json:"liters"`
}

func (s *Service) Edition(ctx context.Context, id string, r Request) (domain.Edition, error) {
	var edition domain.Edition
	if !domain.ValidBrand(r.Brand) || r.Liters < 10 || r.Liters > 100 || len(r.City) != 7 || r.Revision == "" {
		return edition, domain.ErrInvalid
	}
	if s.Billing == nil {
		return edition, domain.ErrInactive
	}
	err := s.Store.InTransaction(ctx, func(tx pgx.Tx) error {
		st, err := s.Billing.LockedStatus(ctx, tx, id)
		if err != nil {
			return err
		}
		if !st.Active {
			return domain.ErrInactive
		}
		rows, err := s.Store.Samples(ctx, tx, r.City)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != r.City || rows[0].Revision != r.Revision || !s.current(rows[0]) {
			return domain.ErrScope
		}
		edition, err = domain.Create(rows[0], r.Brand, r.Liters)
		if err != nil {
			return err
		}
		return s.Store.Claim(ctx, tx, id, st.Start, edition)
	})
	if err != nil {
		return domain.Edition{}, err
	}
	return edition, nil
}
