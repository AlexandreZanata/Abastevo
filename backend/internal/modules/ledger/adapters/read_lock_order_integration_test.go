//go:build integration

package adapters

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/application"
)

// A read of an account that has no ledger consent row yet takes the account
// before that row, as a paid write does (B-BR-PR12a): the other order
// deadlocks. The answers stay the ones of an empty ledger.
func TestLedgerReadsRacePaidWriteWithoutConsentRow(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	vehicle := newVehicle(t, pool, owner)
	store := NewStore(pool)
	// The API's entitlement check holds the account row for update.
	store.Paid = func(ctx context.Context, tx pgx.Tx, account string) error {
		_, err := tx.Exec(ctx, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", account)
		return err
	}
	ctx := context.Background()
	for name, read := range map[string]func() error{
		"report": func() error {
			_, err := store.GetReport(ctx, owner, 2026, 3, "UTC")
			if errors.Is(err, errNotFound()) {
				return nil
			}
			return errors.Join(errors.New("want not found"), err)
		},
		"consumption": func() error {
			_, err := store.ConsumptionRows(ctx, owner, vehicle, "2026-01-01T00:00:00Z", "2026-12-01T00:00:00Z", 10)
			return err
		},
	} {
		for round := range 150 {
			batch := application.Batch{Commands: []application.Command{refuelCommand(t, newid(t), vehicle, 0)}}
			start := make(chan struct{})
			var wg sync.WaitGroup
			var readErr, writeErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				readErr = read()
			}()
			go func() {
				defer wg.Done()
				<-start
				_, writeErr = store.Apply(ctx, owner, batch)
			}()
			close(start)
			wg.Wait()
			if readErr != nil {
				t.Fatalf("%s round %d: read: %v", name, round, readErr)
			}
			// No consent was given, so the write is refused.
			if writeErr == nil || writeErr.Error() != errDenied().Error() {
				t.Fatalf("%s round %d: write: %v", name, round, writeErr)
			}
		}
	}
}

// With the consent row there is nothing to create, so a read does not wait for
// another request that holds the account, such as a cloud push.
func TestLedgerReadsDoNotWaitForTheAccountWithAConsentRow(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	vehicle := newVehicle(t, pool, owner)
	store := NewStore(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "INSERT INTO ledger_consent(account_id) VALUES($1)", owner); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", owner); err != nil {
		t.Fatal(err)
	}
	// A read that waits ends as unavailable at its own deadline.
	if _, err := store.GetReport(ctx, owner, 2026, 3, "UTC"); !errors.Is(err, errNotFound()) {
		t.Error("report:", err)
	}
	if _, err := store.ConsumptionRows(ctx, owner, vehicle, "2026-01-01T00:00:00Z", "2026-12-01T00:00:00Z", 10); err != nil {
		t.Error("consumption:", err)
	}
}
