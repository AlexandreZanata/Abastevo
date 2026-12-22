package application

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	"github.com/jackc/pgx/v5"
)

// surveys answers the catalog query; the other ports stay unused.
type surveys struct {
	Store
	reads  atomic.Int64
	answer func(context.Context) ([]domain.City, error)
}

func (s *surveys) InTransaction(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }
func (s *surveys) Samples(ctx context.Context, _ pgx.Tx, _ string) ([]domain.City, error) {
	s.reads.Add(1)
	return s.answer(ctx)
}

func surveyed(id, start, end string) domain.City {
	return domain.City{ID: id, Name: "Cidade", UF: "MT", URL: "https://abastevo.com.br/precos/gasolina-comum/mt/cidade/",
		Start: start, End: end, Count: 9, Min: 5000, Max: 6000, Revision: "r1"}
}

var errDatabase = errors.New("database is down")

// Waiting for another reader's query is not a duty: a reader who left goes.
func TestCatalogReaderWhoLeftDoesNotWaitForTheQuery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		store := &surveys{answer: func(context.Context) ([]domain.City, error) { <-release; return nil, nil }}
		s := &Service{Store: store, Now: time.Now}
		go func() { _, _ = s.Catalog(t.Context()) }()
		synctest.Wait()
		gone, leave := context.WithCancel(t.Context())
		leave()
		left := make(chan error, 1)
		go func() { _, err := s.Catalog(gone); left <- err }()
		synctest.Wait()
		select {
		case err := <-left:
			if !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		default:
			t.Error("a reader with a cancelled request still waits for the query")
		}
		close(release)
	})
}

// A failing database gets one query, not one per waiting reader, and is asked
// again a few seconds later.
func TestCatalogAsksAFailingDatabaseOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &surveys{answer: func(context.Context) ([]domain.City, error) {
			time.Sleep(15 * time.Second)
			return nil, errDatabase
		}}
		s := &Service{Store: store, Now: time.Now}
		started := time.Now()
		var readers sync.WaitGroup
		for range 20 {
			readers.Go(func() {
				if _, err := s.Catalog(t.Context()); !errors.Is(err, errDatabase) {
					t.Error(err)
				}
			})
		}
		readers.Wait()
		if n, took := store.reads.Load(), time.Since(started); n != 1 || took != 15*time.Second {
			t.Errorf("%d queries in %v, want one in 15 s", n, took)
		}
		store.answer = func(context.Context) ([]domain.City, error) { return []domain.City{}, nil }
		time.Sleep(catalogRetry)
		if _, err := s.Catalog(t.Context()); err != nil || store.reads.Load() != 2 {
			t.Error("the failure outlived its few seconds:", err, store.reads.Load())
		}
	})
}

// The query of a reader who leaves says nothing about the database: the next
// reader asks again at once.
func TestCatalogDoesNotRememberACancelledReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &surveys{answer: func(ctx context.Context) ([]domain.City, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
				return []domain.City{}, nil
			}
		}}
		s := &Service{Store: store, Now: time.Now}
		gone, leave := context.WithCancel(t.Context())
		go func() { _, _ = s.Catalog(gone) }()
		synctest.Wait()
		next := make(chan error, 1)
		go func() { _, err := s.Catalog(t.Context()); next <- err }()
		synctest.Wait()
		leave()
		if err := <-next; err != nil {
			t.Error(err)
		}
	})
}

// The last good list bridges a short failure, but a survey never outlives its
// two weeks, whether the list is fresh or old.
func TestCatalogServesTheLastGoodListWithinItsDates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// synctest starts at 2000-01-01 00:00 UTC, still 31 December in Brazil.
		cities := []domain.City{surveyed("5107909", "1999-12-11", "1999-12-17"), surveyed("5103403", "1999-12-19", "1999-12-25")}
		store := &surveys{answer: func(context.Context) ([]domain.City, error) { return cities, nil }}
		s := &Service{Store: store, Now: time.Now}
		expect := func(when string, want int) {
			t.Helper()
			if list, err := s.Catalog(t.Context()); err != nil || len(list) != want {
				t.Errorf("%s: %d cities, %v; want %d", when, len(list), err, want)
			}
		}
		time.Sleep(3*time.Hour - 30*time.Second) // 23:59:30 in Brazil.
		expect("last seconds of the two weeks", 2)
		time.Sleep(40 * time.Second)
		expect("past midnight, inside the minute", 1)
		if n := store.reads.Load(); n != 1 {
			t.Error("queries:", n)
		}

		store.answer = func(context.Context) ([]domain.City, error) { return nil, errDatabase }
		time.Sleep(time.Minute)
		expect("database down", 1)
		expect("still down", 1)
		if n := store.reads.Load(); n != 2 {
			t.Error("queries while down:", n)
		}
		time.Sleep(catalogGrace)
		if _, err := s.Catalog(t.Context()); !errors.Is(err, errDatabase) {
			t.Error("an old list outlived its grace:", err)
		}
	})
}
