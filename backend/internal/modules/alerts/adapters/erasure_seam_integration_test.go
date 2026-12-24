//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
)

func holdTx(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rollback(tx) })
	if _, err = tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
	return tx
}

// awaitLocks returns once that many statements wait for a lock, or done closes.
func awaitLocks(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing waits for the lock")
		}
	}
}

// deliveredCandidate is an inbox item of a new rule, waiting or dispatched.
func deliveredCandidate(t *testing.T, pool *pgxpool.Pool, store *Store, owner string, now time.Time, dispatch bool) string {
	t.Helper()
	station := pricedStation(t, pool, now)
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	evaluateAt(t, store, owner, rule, now, 1)
	if dispatch {
		if _, err := store.Dispatch(t.Context(), now, 25); err != nil {
			t.Fatal(err)
		}
	}
	return rule
}

func deleteAccount(t *testing.T, pool *pgxpool.Pool, id string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE accounts SET status='deleted' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
}

// An account deleted before the rule keeps its rows: its due candidates must
// neither be written nor take the places of the others.
func TestDispatchPassesOverADeletedAccount(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime()
	gone, other := newAccount(t, pool), newAccount(t, pool)
	deliveredCandidate(t, pool, store, gone, now, false)
	deliveredCandidate(t, pool, store, other, now.Add(time.Minute), false)
	deleteAccount(t, pool, gone)
	dispatchAt(t, store, now.Add(time.Minute), 1, application.DispatchResult{Dispatched: 1})
	var waiting int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM alert_inbox WHERE account_id=$1 AND status='evaluated' AND NOT payload ? 'dispatch_status'", gone).Scan(&waiting); err != nil || waiting != 1 {
		t.Fatal("candidate of a deleted account written", waiting, err)
	}
}

// Retention never writes a marker for a deleted account, nor while a deletion
// of the account is being committed.
func TestRetentionKeepsNothingOfADeletedAccount(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := t.Context()
	now := alertEvaluationTime()
	owner := newAccount(t, pool)
	deliveredCandidate(t, pool, store, owner, now, true)
	later := now.Add(31 * 24 * time.Hour)
	if _, err := pool.Exec(ctx, "UPDATE community_current_prices SET expires_at=$1", later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	stamp := func() (at time.Time, retired bool) {
		if err := pool.QueryRow(ctx, "SELECT created_at,payload ? 'retired' FROM alert_inbox WHERE account_id=$1", owner).Scan(&at, &retired); err != nil {
			t.Fatal(err)
		}
		return at, retired
	}
	before, _ := stamp()
	deletion := holdTx(t, pool, "UPDATE accounts SET status='deleted' WHERE id=$1", owner)
	if _, _, err := store.PurgeInbox(ctx, later, 500); err != nil {
		t.Fatal(err)
	}
	if at, retired := stamp(); retired || !at.Equal(before) {
		t.Fatal("item rewritten during the deletion", at, retired)
	}
	if err := deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	purged, _, err := store.PurgeInbox(ctx, later, 500)
	if err != nil || purged != 1 || alertContentOf(t, pool, "alert_inbox", owner) != 0 {
		t.Fatal("a deleted account keeps a marker", purged, err)
	}
}

func alertContentOf(t *testing.T, pool *pgxpool.Pool, table, owner string) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE account_id=$1", owner).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Rows that another statement removes during a batch must not make it look
// like the last one.
func TestEraseAccountBatchSeesWhatIsLeft(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := t.Context()
	owner := newAccount(t, pool)
	// Ascending ids, so that any plan of the batch reaches the first one first.
	for _, id := range []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000003"} {
		if _, err := pool.Exec(ctx, "INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload) VALUES($1,$2,$2,'{}')", owner, id); err != nil {
			t.Fatal(err)
		}
	}
	deleteAccount(t, pool, owner)
	purge := holdTx(t, pool, "DELETE FROM alert_inbox WHERE inbox_id=(SELECT inbox_id FROM alert_inbox WHERE account_id=$1 ORDER BY inbox_id LIMIT 1)", owner)
	type answer struct {
		done bool
		err  error
	}
	erased := make(chan answer, 1)
	go func() {
		done, err := store.EraseAccountBatch(ctx, owner, 2)
		erased <- answer{done, err}
	}()
	awaitLocks(t, pool, 1)
	if err := purge.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-erased
	if got.err != nil || got.done != (alertContentOf(t, pool, "alert_inbox", owner) == 0) {
		t.Fatal("batch", got, alertContentOf(t, pool, "alert_inbox", owner))
	}
}

// The owner's erasure takes the account before the rules (B-BR-PR33).
func TestEraseAllKeepsTheLockOrder(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := t.Context()
	owner := newAccount(t, pool)
	rule := saveRule(t, store, owner, 0, []string{newStation(t, pool)}, threshold("community", "STANDARD", 6200))
	holder := holdTx(t, pool, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", owner)
	erased := make(chan error, 1)
	go func() { erased <- store.EraseAll(ctx, owner) }()
	awaitLocks(t, pool, 1)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := holder.Exec(short, "SELECT 1 FROM alert_rules WHERE rule_id=$1 FOR UPDATE", rule); err != nil {
		t.Fatal("the holder of the account cannot take the rule", err)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-erased; err != nil {
		t.Fatal(err)
	}
}

// A deletion committed while the provider is called leaves the item unwritten,
// and nothing is sent or revoked for a deleted account afterwards.
type deletingProvider struct{ during func() }

func (p deletingProvider) Send(context.Context, string, application.PushPayload) (string, error) {
	p.during()
	return "provider-msg-1", nil
}

func TestSenderWritesNothingForADeletedAccount(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := t.Context()
	now := alertEvaluationTime()
	owner := newAccount(t, pool)
	deliveredCandidate(t, pool, store, owner, now, true)
	if err := store.EnrollToken(ctx, owner, "synthetic-token"); err != nil {
		t.Fatal(err)
	}
	var inbox string
	if err := pool.QueryRow(ctx, "SELECT inbox_id::text FROM alert_inbox WHERE account_id=$1", owner).Scan(&inbox); err != nil {
		t.Fatal(err)
	}
	calls := 0
	store.Sender = deletingProvider{func() { calls++; deleteAccount(t, pool, owner) }}
	if _, err := store.SendInbox(ctx, owner, inbox, "synthetic-token"); !errors.Is(err, errNotFound()) {
		t.Error("send recorded", err)
	}
	var written int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM alert_inbox WHERE account_id=$1 AND (status='sent' OR payload ? 'provider_message_id')", owner).Scan(&written); err != nil || written != 0 {
		t.Error("item written after the deletion", written, err)
	}
	if _, err := store.SendInbox(ctx, owner, inbox, "synthetic-token"); !errors.Is(err, errNotFound()) || calls != 1 {
		t.Error("sent to a deleted account", calls, err)
	}
	if err := store.RevokeToken(ctx, owner, "synthetic-token"); !errors.Is(err, errNotFound()) {
		t.Error("revocation written", err)
	}
}
