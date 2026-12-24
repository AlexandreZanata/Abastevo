//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// A reactivation that read "suspended" before a deletion committed must not
// write over it: the account would be live again with its erasure request open.
func TestReactivationNeverUndoesADeletion(t *testing.T) {
	svc, _, _ := freshService(t)
	store := svc.Store.(*PGStore)
	ctx := context.Background()
	id := testUUID(1900)
	if _, err := store.pool.Exec(ctx, "INSERT INTO accounts(id,alias,status,created_at) VALUES($1,'synthetic-race','suspended',now())", id); err != nil {
		t.Fatal(err)
	}
	deletion, err := store.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = deletion.Rollback(ctx) }()
	if _, err = deletion.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	reactivated := make(chan error, 1)
	go func() { reactivated <- store.ReactivateAccount(ctx, id) }()
	select {
	case err := <-reactivated:
		t.Fatal("the reactivation did not wait for the deletion", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err = deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-reactivated; !errors.Is(err, domain.ErrAccountDeleted) {
		t.Fatal("reactivation accepted", err)
	}
	var status string
	if err = store.pool.QueryRow(ctx, "SELECT status FROM accounts WHERE id=$1", id).Scan(&status); err != nil || status != domain.StatusDeleted {
		t.Fatal("deletion undone", status, err)
	}
}
