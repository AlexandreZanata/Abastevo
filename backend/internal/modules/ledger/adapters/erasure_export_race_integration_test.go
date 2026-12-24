//go:build integration

package adapters

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/application"
	privacy "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
)

// The erasure takes the account row before the ledger rows, as every ledger
// write does, also when it discards the account exports (B-BR-EXP-06): a sync
// running beside it must not deadlock with it.
func TestLedgerApplyRacesEraseAllWithExportDiscard(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	vehicle := newVehicle(t, pool, owner)
	store := NewStore(pool)
	store.DiscardExports = privacy.DiscardAccountExports
	// The API's entitlement check holds the account row for update.
	store.Paid = func(ctx context.Context, tx pgx.Tx, account string) error {
		_, err := tx.Exec(ctx, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", account)
		return err
	}
	ctx := context.Background()
	for round := range 20 {
		ensureConsent(t, store, owner)
		batch := application.Batch{Commands: []application.Command{refuelCommand(t, newid(t), vehicle, 0)}}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var applied, erased error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, applied = store.Apply(ctx, owner, batch)
		}()
		go func() {
			defer wg.Done()
			<-start
			erased = store.EraseAll(ctx, owner)
		}()
		close(start)
		wg.Wait()
		if erased != nil {
			t.Fatalf("round %d: erasure: %v", round, erased)
		}
		// A sync that comes after the erasure finds the consent off.
		if applied != nil && applied.Error() != errDenied().Error() {
			t.Fatalf("round %d: sync: %v", round, applied)
		}
	}
}
