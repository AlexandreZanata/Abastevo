//go:build integration

package main

import (
	"testing"
	"time"
)

// The rows of the cloud snapshots are the only record of their objects. A worker
// without object storage keeps them, and the deletion of the account open.
func TestWorkerKeepsADeletionOpenWhileItsSnapshotsHaveNoStorage(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	account := linkID(1, 1)
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-owner','deleted')`, account)
	exec(`INSERT INTO cloud_snapshots(account_id,snapshot_id,revision,epoch,consent_revision,byte_size,checksum,status,object_key)
		VALUES($1::uuid,gen_random_uuid(),1,1,1,2,repeat('a',64),'READY','snapshots/'||$1||'/1/synthetic.json')`, account)
	exec(`INSERT INTO alert_push_tokens(account_id,token) VALUES($1,'synthetic-token')`, account)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,now(),'2000-01-01')`, account)

	log := startWorker(t, workerLogin(t, pool))
	var attempted, completed bool
	for deadline := time.Now().Add(60 * time.Second); !attempted; time.Sleep(100 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT lease_nonce IS NULL AND next_attempt_at>'2001-01-01', completed_at IS NOT NULL
			FROM account_erasure_requests WHERE account_id=$1`, account).Scan(&attempted, &completed); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no erasure pass ended\n%s", log())
		}
	}
	var snapshots, tokens int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM cloud_snapshots WHERE account_id=$1), (SELECT count(*) FROM alert_push_tokens WHERE account_id=$1)`, account).Scan(&snapshots, &tokens); err != nil {
		t.Fatal(err)
	}
	if completed || snapshots != 1 || tokens != 0 {
		t.Errorf("completed=%v with %d snapshots and %d alert tokens left, want an open deletion that keeps only the snapshot\n%s", completed, snapshots, tokens, log())
	}
}
