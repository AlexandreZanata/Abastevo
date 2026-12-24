//go:build integration

package adapters

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/application"
)

func ledgerContent(t *testing.T, pool *pgxpool.Pool, accountID string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM ledger_records WHERE account_id=$1 AND (NOT deleted OR payload<>'{}'))
		+(SELECT count(*) FROM ledger_operations WHERE account_id=$1)
		+(SELECT count(*) FROM ledger_gaps WHERE account_id=$1)
		+(SELECT count(*) FROM ledger_segments WHERE account_id=$1)
		+(SELECT count(*) FROM ledger_reports WHERE account_id=$1)
		+(SELECT count(*) FROM ledger_consent WHERE account_id=$1 AND mask<>0)`, accountID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func deleteAccountRow(t *testing.T, pool *pgxpool.Pool, accountID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), "UPDATE accounts SET status='deleted' WHERE id=$1", accountID); err != nil {
		t.Fatal(err)
	}
}

func seedOwner(t *testing.T, pool *pgxpool.Pool, store *Store, records int) (string, string) {
	t.Helper()
	owner := newAccount(t, pool)
	vehicle := newVehicle(t, pool, owner)
	ensureConsent(t, store, owner)
	ctx := context.Background()
	for range records {
		if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{expenseCommand(t, newid(t), vehicle, 0)}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.OpenSegment(ctx, owner, vehicle, "reset"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeclareGap(ctx, owner, vehicle, newid(t), "", "", "synthetic"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BuildReport(ctx, owner, 2026, 3, "America/Sao_Paulo"); err != nil {
		t.Fatal(err)
	}
	return owner, vehicle
}

func TestLedgerEraseAccountBatchIsBoundedAndKeepsOthers(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, _ := seedOwner(t, pool, store, 5)
	other, _ := seedOwner(t, pool, store, 2)
	before := ledgerContent(t, pool, other)
	deleteAccountRow(t, pool, owner)
	if _, err := store.EraseAccountBatch(ctx, owner, 0); err == nil {
		t.Fatal("unbounded batch admitted")
	}
	done, err := store.EraseAccountBatch(ctx, owner, 2)
	if err != nil || done {
		t.Fatal("first batch", done, err)
	}
	var live int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM ledger_records WHERE account_id=$1 AND NOT deleted", owner).Scan(&live); err != nil || live != 3 {
		t.Fatal("a batch must be bounded", live, err)
	}
	for range 4 {
		if done, err = store.EraseAccountBatch(ctx, owner, 2); err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if !done || ledgerContent(t, pool, owner) != 0 {
		t.Fatal("content left", done, ledgerContent(t, pool, owner))
	}
	if done, err = store.EraseAccountBatch(ctx, owner, 2); err != nil || !done {
		t.Fatal("a rerun must be a no-op", done, err)
	}
	if got := ledgerContent(t, pool, other); got != before {
		t.Fatal("other account changed", got, before)
	}
	found, err := store.ContentAccounts(ctx, []string{owner, other})
	if err != nil || len(found) != 1 || found[0] != other {
		t.Fatal("content accounts", found, err)
	}
}

func TestLedgerRefusesEveryWriteOfADeletedAccount(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, vehicle := seedOwner(t, pool, store, 1)
	deleteAccountRow(t, pool, owner)
	if done, err := store.EraseAccountBatch(ctx, owner, 100); err != nil || !done {
		t.Fatal(done, err)
	}
	for name, write := range map[string]func() error{
		"consent": func() error {
			_, err := store.SetConsent(ctx, owner, []string{"expense"}, true)
			return err
		},
		"sync": func() error {
			_, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{expenseCommand(t, newid(t), vehicle, 0)}})
			return err
		},
		"segment": func() error { _, err := store.OpenSegment(ctx, owner, vehicle, "reset"); return err },
		"gap":     func() error { _, err := store.DeclareGap(ctx, owner, vehicle, newid(t), "", "", "late"); return err },
		"report":  func() error { _, err := store.BuildReport(ctx, owner, 2026, 3, "America/Sao_Paulo"); return err },
	} {
		if err := write(); !errors.Is(err, errDenied()) {
			t.Error(name, "admitted", err)
		}
	}
	if n := ledgerContent(t, pool, owner); n != 0 {
		t.Fatal("content came back", n)
	}
}

// A sync that started before the deletion was committed waits for it and is
// then refused; syncs that run during the erasure leave nothing behind.
func TestLedgerSyncDuringDeletionLeavesNothing(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, vehicle := seedOwner(t, pool, store, 3)

	deletion, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(deletion)
	if _, err = deletion.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	late := application.Batch{Commands: []application.Command{expenseCommand(t, newid(t), vehicle, 0)}}
	refused := make(chan error, 1)
	go func() { _, err := store.Apply(ctx, owner, late); refused <- err }()
	select {
	case err := <-refused:
		t.Fatal("the sync did not wait for the deletion", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err = deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-refused; !errors.Is(err, errDenied()) {
		t.Fatal("late sync admitted", err)
	}

	second, secondVehicle := seedOwner(t, pool, store, 3)
	batches := make([]application.Batch, 40)
	for i := range batches {
		batches[i] = application.Batch{Commands: []application.Command{expenseCommand(t, newid(t), secondVehicle, 0)}}
	}
	var group sync.WaitGroup
	for _, batch := range batches {
		group.Go(func() {
			// Accepted before the deletion or refused after it; never a failure.
			if _, err := store.Apply(ctx, second, batch); err != nil && !errors.Is(err, errDenied()) {
				t.Error("sync", err)
			}
		})
	}
	deleteAccountRow(t, pool, second)
	for done := false; !done; {
		if done, err = store.EraseAccountBatch(ctx, second, 2); err != nil {
			t.Fatal(err)
		}
	}
	group.Wait()
	if n := ledgerContent(t, pool, second); n != 0 {
		t.Fatal("a concurrent sync left content", n)
	}
}

// The batch erasure is irreversible, so it accepts only a deleted account, and
// a database failure keeps its cause for the worker log.
func TestLedgerEraseAccountBatchRefusesALiveAccountAndNamesItsCause(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, _ := seedOwner(t, pool, store, 2)
	before := ledgerContent(t, pool, owner)
	for _, status := range []string{"active", "suspended"} {
		if _, err := pool.Exec(ctx, "UPDATE accounts SET status=$2 WHERE id=$1", owner, status); err != nil {
			t.Fatal(err)
		}
		if done, err := store.EraseAccountBatch(ctx, owner, 100); !errors.Is(err, errDenied()) || done {
			t.Fatal(status, "account erased", done, err)
		}
		if got := ledgerContent(t, pool, owner); got != before {
			t.Fatal(status, "account lost content", got, before)
		}
	}
	deleteAccountRow(t, pool, owner)
	for _, sql := range []string{
		`CREATE FUNCTION synthetic_refusal() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''synthetic failure''; END'`,
		`CREATE TRIGGER synthetic_refusal BEFORE DELETE ON ledger_gaps FOR EACH STATEMENT EXECUTE FUNCTION synthetic_refusal()`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.EraseAccountBatch(ctx, owner, 100); err == nil || !strings.Contains(err.Error(), "synthetic failure") {
		t.Fatal("cause hidden", err)
	}
}

// What is left of an erased record says nothing about the person: no instant,
// vehicle or odometer segment, also for records the owner had deleted before.
func TestLedgerEraseAccountBatchLeavesNoActivityInTheFences(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, _ := seedOwner(t, pool, store, 5)
	if _, err := pool.Exec(ctx, `UPDATE ledger_records SET voided=true,segment_no=2 WHERE account_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ledger_records SET payload='{}',deleted=true WHERE account_id=$1
		AND id IN (SELECT id FROM ledger_records WHERE account_id=$1 LIMIT 3)`, owner); err != nil {
		t.Fatal(err)
	}
	deleteAccountRow(t, pool, owner)
	var err error
	for done, batch := false, 0; !done; batch++ {
		if done, err = store.EraseAccountBatch(ctx, owner, 2); err != nil || batch > 10 {
			t.Fatal(done, batch, err)
		}
	}
	var total, telling int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT deleted OR payload<>'{}' OR voided OR segment_no<>1
		OR occurred_at<>'epoch' OR vehicle_id<>'00000000-0000-0000-0000-000000000000')
		FROM ledger_records WHERE account_id=$1`, owner).Scan(&total, &telling); err != nil || total != 5 || telling != 0 {
		t.Fatal("fences", total, telling, err)
	}
}
