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

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
)

func alertContent(t *testing.T, pool *pgxpool.Pool, accountID string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM alert_rules WHERE account_id=$1 AND (NOT deleted OR payload<>'{}'))
		+(SELECT count(*) FROM alert_inbox WHERE account_id=$1)
		+(SELECT count(*) FROM alert_operations WHERE account_id=$1)
		+(SELECT count(*) FROM alert_push_tokens WHERE account_id=$1)`, accountID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ruleBatch(t *testing.T, station, ruleID string) application.Batch {
	t.Helper()
	return application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, Payload: rulePayload(t, station)}}}
}

// seedAlerts leaves a live rule, a deleted one that still has its content, two
// receipts and more, one inbox row and two push tokens.
func seedAlerts(t *testing.T, pool *pgxpool.Pool, store *Store, station string) string {
	t.Helper()
	ctx := context.Background()
	owner := newAccount(t, pool)
	gone := newid(t)
	for _, ruleID := range []string{newid(t), gone} {
		if _, err := store.Apply(ctx, owner, ruleBatch(t, station, ruleID)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: gone, ExpectedRevision: 1, Delete: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload) VALUES($1,$2,$3,'{}')", owner, newid(t), gone); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"synthetic-first", "synthetic-second"} {
		if err := store.EnrollToken(ctx, owner, token); err != nil {
			t.Fatal(err)
		}
	}
	return owner
}

func TestAlertsEraseAllRemovesTokensAndDeletedRuleContent(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	station := newStation(t, pool)
	owner := seedAlerts(t, pool, store, station)
	other := seedAlerts(t, pool, store, station)
	before := alertContent(t, pool, other)
	if err := store.EraseAll(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	if n := alertContent(t, pool, owner); n != 0 {
		t.Fatal("content left", n)
	}
	if got := alertContent(t, pool, other); got != before {
		t.Fatal("other account changed", got, before)
	}
}

func TestAlertsEraseAccountBatchIsBoundedAndRefusesLaterWrites(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	station := newStation(t, pool)
	owner := seedAlerts(t, pool, store, station)
	other := seedAlerts(t, pool, store, station)
	before := alertContent(t, pool, other)
	if _, err := pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EraseAccountBatch(ctx, owner, 0); err == nil {
		t.Fatal("unbounded batch admitted")
	}
	done, err := store.EraseAccountBatch(ctx, owner, 1)
	if err != nil || done || alertContent(t, pool, owner) == 0 {
		t.Fatal("first batch", done, err)
	}
	for range 8 {
		if done, err = store.EraseAccountBatch(ctx, owner, 1); err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if !done || alertContent(t, pool, owner) != 0 {
		t.Fatal("content left", done, alertContent(t, pool, owner))
	}
	for name, write := range map[string]func() error{
		"rules": func() error { _, err := store.Apply(ctx, owner, ruleBatch(t, station, newid(t))); return err },
		"token": func() error { return store.EnrollToken(ctx, owner, "synthetic-late") },
		"evaluate": func() error {
			_, err := store.Evaluate(ctx, owner, newid(t), "", 10, alertEvaluationTime())
			return err
		},
	} {
		if err := write(); !errors.Is(err, errNotFound()) {
			t.Error(name, "admitted", err)
		}
	}
	if n := alertContent(t, pool, owner); n != 0 {
		t.Fatal("content came back", n)
	}
	if got := alertContent(t, pool, other); got != before {
		t.Fatal("other account changed", got, before)
	}
	found, err := store.ContentAccounts(ctx, []string{owner, other})
	if err != nil || len(found) != 1 || found[0] != other {
		t.Fatal("content accounts", found, err)
	}
}

// A write that started before the deletion was committed waits for it and is
// then refused; writes that run during the erasure leave nothing behind.
func TestAlertsSyncDuringDeletionLeavesNothing(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	station := newStation(t, pool)
	owner := seedAlerts(t, pool, store, station)

	deletion, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(deletion)
	if _, err = deletion.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	refused := make(chan error, 1)
	go func() { refused <- store.EnrollToken(ctx, owner, "synthetic-late") }()
	select {
	case err := <-refused:
		t.Fatal("the enrollment did not wait for the deletion", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err = deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-refused; !errors.Is(err, errNotFound()) {
		t.Fatal("late enrollment admitted", err)
	}

	second := seedAlerts(t, pool, store, station)
	var group sync.WaitGroup
	for i := range 30 {
		group.Go(func() {
			err := store.EnrollToken(ctx, second, "synthetic-"+string(rune('A'+i)))
			if err != nil && !errors.Is(err, errNotFound()) {
				t.Error("enrollment", err)
			}
		})
	}
	if _, err = pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", second); err != nil {
		t.Fatal(err)
	}
	for done := false; !done; {
		if done, err = store.EraseAccountBatch(ctx, second, 3); err != nil {
			t.Fatal(err)
		}
	}
	group.Wait()
	if n := alertContent(t, pool, second); n != 0 {
		t.Fatal("a concurrent write left content", n)
	}
}

// The batch erasure is irreversible, so it accepts only a deleted account, and
// a database failure keeps its cause for the worker log.
func TestAlertsEraseAccountBatchRefusesALiveAccountAndNamesItsCause(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := seedAlerts(t, pool, store, newStation(t, pool))
	before := alertContent(t, pool, owner)
	for _, status := range []string{"active", "suspended"} {
		if _, err := pool.Exec(ctx, "UPDATE accounts SET status=$2 WHERE id=$1", owner, status); err != nil {
			t.Fatal(err)
		}
		if done, err := store.EraseAccountBatch(ctx, owner, 100); !errors.Is(err, errNotFound()) || done {
			t.Fatal(status, "account erased", done, err)
		}
		if got := alertContent(t, pool, owner); got != before {
			t.Fatal(status, "account lost content", got, before)
		}
	}
	for _, sql := range []string{
		`UPDATE accounts SET status='deleted'`,
		`CREATE FUNCTION synthetic_refusal() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''synthetic failure''; END'`,
		`CREATE TRIGGER synthetic_refusal BEFORE DELETE ON alert_push_tokens FOR EACH STATEMENT EXECUTE FUNCTION synthetic_refusal()`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.EraseAccountBatch(ctx, owner, 100); err == nil || !strings.Contains(err.Error(), "synthetic failure") {
		t.Fatal("cause hidden", err)
	}
}
