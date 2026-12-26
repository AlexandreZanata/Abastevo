//go:build integration

package adapters

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/domain"
)

// GIVEN an account with snapshots in every state, WHEN it is deleted, THEN its
// objects, rows and restore receipts go in bounded batches, a row never before
// its object, and an upload under way is waited for.
func TestEraseSnapshotsBatchLeavesNothingOfADeletedAccount(t *testing.T) {
	pool := freshDB(t)
	owner, other := seedOwner(t, pool), seedOwner(t, pool)
	ctx, fake := t.Context(), newFakeObjects()
	store := NewStore(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(account, status, age string) (key string) {
		t.Helper()
		id := newid(t)
		key = snapshotKey(account, 1, id)
		exec(`INSERT INTO cloud_snapshots(account_id,snapshot_id,revision,epoch,consent_revision,byte_size,checksum,status,object_key,created_at)
			VALUES($1,$2,1,1,1,2,repeat('a',64),$3,$4,clock_timestamp()-$5::interval)`, account, id, status, key, age)
		fake.data[key] = []byte("{}")
		exec(`INSERT INTO cloud_restores(account_id,restore_id,snapshot_id,pre_revision,post_revision,receipt) VALUES($1,gen_random_uuid(),$2,1,1,'{}')`, account, id)
		return key
	}
	left := func(account string) string {
		t.Helper()
		var rows, restores int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM cloud_snapshots WHERE account_id=$1),(SELECT count(*) FROM cloud_restores WHERE account_id=$1)`, account).Scan(&rows, &restores); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(rows, " rows, ", restores, " restores, ", len(fake.data), " objects")
	}
	for _, status := range []string{"READY", "FAILED", "PENDING"} {
		add(owner.AccountID, status, "1 hour")
	}
	uploading := add(owner.AccountID, "PENDING", "0")
	kept := add(other.AccountID, "READY", "1 hour")

	if done, err := store.EraseSnapshotsBatch(ctx, owner.AccountID, 2); done || !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("active account: %v, %v", done, err)
	}
	exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, owner.AccountID)
	if done, err := store.EraseSnapshotsBatch(ctx, owner.AccountID, 2); done || err == nil {
		t.Fatalf("no object storage: %v, %v", done, err)
	}
	store.Objects, fake.failDelete = fake, true
	if done, err := store.EraseSnapshotsBatch(ctx, owner.AccountID, 2); done || err == nil {
		t.Fatalf("failing object storage: %v, %v", done, err)
	}
	if got := left(owner.AccountID); got != "4 rows, 0 restores, 5 objects" {
		t.Fatalf("after the failures: %s", got)
	}
	fake.failDelete = false
	for batch, want := range []string{"2 rows, 0 restores, 3 objects", "1 rows, 0 restores, 2 objects", "1 rows, 0 restores, 2 objects"} {
		if done, err := store.EraseSnapshotsBatch(ctx, owner.AccountID, 2); done || err != nil || left(owner.AccountID) != want {
			t.Fatalf("batch %d: %v, %v, %s, want %s", batch, done, err, left(owner.AccountID), want)
		}
	}
	exec(`UPDATE cloud_snapshots SET created_at=created_at-interval '1 minute' WHERE object_key=$1`, uploading)
	if done, err := store.EraseSnapshotsBatch(ctx, owner.AccountID, 2); !done || err != nil || left(owner.AccountID) != "0 rows, 0 restores, 1 objects" {
		t.Fatalf("last batch: %v, %v, %s", done, err, left(owner.AccountID))
	}
	if _, ok := fake.data[kept]; !ok || left(other.AccountID) != "1 rows, 1 restores, 1 objects" {
		t.Fatalf("the other account: %s", left(other.AccountID))
	}
}
