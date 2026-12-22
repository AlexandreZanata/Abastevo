//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// The API has few connections. Parallel requests for one address must wait
// without them, or everybody else waits too (B-BR-A02).
func TestPGWaitingForAnAddressLeavesTheConnectionsToOthers(t *testing.T) {
	svc, clock, _ := freshService(t)
	const address = "busy@example.invalid"
	owner := pgNamedSignUp(t, svc, address, "482916")
	clock.advance(61 * time.Second)
	pgRequest(t, svc, address)

	big := svc.Store.(*PGStore).pool
	cfg := big.Config()
	cfg.MaxConns = 3
	small, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(small.Close)
	svc.Store = NewPGStore(small)

	holder, err := big.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('recovery-email:' || $1, 0))", domain.AddressHash(address)); err != nil {
		t.Fatal(err)
	}

	const parallel = 12
	done := make(chan error, parallel)
	for range parallel {
		go func() {
			_, err := svc.RecoverKey(t.Context(), address, "999999")
			done <- err
		}()
	}
	time.Sleep(200 * time.Millisecond)
	// Somebody else, whose request has nothing to do with this address.
	var longest time.Duration
	for range 20 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		start := time.Now()
		var one int
		err := small.QueryRow(ctx, "SELECT 1").Scan(&one)
		cancel()
		if err != nil {
			t.Fatalf("another request waited %v for a connection: %v", time.Since(start), err)
		}
		longest = max(longest, time.Since(start))
	}
	t.Logf("%d requests wait for one address, longest wait of another request: %v", parallel, longest)
	for range parallel {
		select {
		case err := <-done:
			if !errors.Is(err, domain.ErrAddressBusy) {
				t.Errorf("recovery beside a held address: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("a recovery still waits for the address")
		}
	}

	if err := holder.Rollback(t.Context()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal(err)
	}
	// Giving up costs no attempt: the mailed code still works.
	got, err := svc.RecoverKey(t.Context(), address, "111111")
	if err != nil || got.Account.ID != owner.Account.ID {
		t.Fatalf("recovery after the wait: %v", err)
	}
}
