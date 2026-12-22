//go:build integration

package adapters

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Business writes open their own transaction on the runner's pool, so a burst
// of writers must never hold every connection while waiting for one more.
func TestConcurrentWritersNeverExhaustTheirOwnPool(t *testing.T) {
	_, wide, contributor := freshRunner(t)
	for _, tc := range []struct {
		name string
		key  func(i int) string
	}{
		{"distinct keys", func(i int) string { return fmt.Sprintf("pool-distinct-%04d", i) }},
		{"one shared key", func(int) string { return "pool-shared-key-0001" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := wide.Config().Copy()
			cfg.MaxConns, cfg.MinConns = 2, 0
			pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
			if err != nil {
				t.Fatalf("pool: %v", err)
			}
			t.Cleanup(pool.Close)
			runner := NewRunner(pool)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var wg sync.WaitGroup
			errs := make(chan error, 12)
			for i := range 12 {
				wg.Go(func() {
					key := idemKey(contributor)
					key.Key = tc.key(i)
					_, err := runner.Do(ctx, key, []byte(`{"a":1}`), func(ctx context.Context, _ pgx.Tx) (int, []byte, error) {
						tx, err := pool.Begin(ctx)
						if err != nil {
							return 0, nil, err
						}
						defer func() { _ = tx.Rollback(ctx) }()
						if _, err := tx.Exec(ctx, `SELECT pg_sleep(0.02)`); err != nil {
							return 0, nil, err
						}
						return 201, []byte(`{"ok":true}`), tx.Commit(ctx)
					})
					errs <- err
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatalf("writer did not finish: %v", err)
				}
			}
		})
	}
}

func TestWriterWaitingForItsTurnHonoursCancellation(t *testing.T) {
	_, wide, contributor := freshRunner(t)
	cfg := wide.Config().Copy()
	cfg.MaxConns, cfg.MinConns = 2, 0
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	runner := NewRunner(pool)
	started, release := make(chan struct{}), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	done := make(chan error, 1)
	go func() {
		key := idemKey(contributor)
		key.Key = "pool-holder-0001"
		_, err := runner.Do(context.Background(), key, []byte(`{}`), func(context.Context, pgx.Tx) (int, []byte, error) {
			close(started)
			<-release
			return 200, []byte(`{}`), nil
		})
		done <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	key := idemKey(contributor)
	key.Key = "pool-waiter-0001"
	ran := false
	if _, err := runner.Do(ctx, key, []byte(`{}`), func(context.Context, pgx.Tx) (int, []byte, error) {
		ran = true
		return 200, []byte(`{}`), nil
	}); err == nil || ran {
		t.Fatalf("cancelled waiter ran=%v err=%v", ran, err)
	}
	finish()
	if err := <-done; err != nil {
		t.Fatalf("holder: %v", err)
	}
}
