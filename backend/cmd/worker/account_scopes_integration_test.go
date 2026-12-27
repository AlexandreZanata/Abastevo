//go:build integration

package main

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// What each part of an account erasure has still to erase: $1 is the account
// and $2 its contributor identity.
var accountScopeContent = map[string]string{
	"quality reports":     "SELECT count(*) FROM quality_reports WHERE account_id=$1 AND $2<>''",
	"station comments":    "SELECT count(*) FROM feedback_comments WHERE account_id=$1 AND deleted_at IS NULL AND $2<>''",
	"forum reports":       "SELECT count(*) FROM forum_reports WHERE account_id=$1 AND detail<>'' AND $2<>''",
	"blocks":              "SELECT count(*) FROM community_user_blocks WHERE blocker_account_id=$1 AND $2<>''",
	"station requests":    "SELECT count(*) FROM profile_claims WHERE account_id=$1 AND state<>'cancelled' AND $2<>''",
	"station suggestions": "SELECT count(*) FROM station_suggestions WHERE account_id=$1 AND $2<>''",
	"notifications":       "SELECT count(*) FROM account_notifications WHERE account_id=$1 AND $2<>''",
	"ledger":              "SELECT count(*) FROM ledger_operations WHERE account_id=$1 AND $2<>''",
	"alerts":              "SELECT count(*) FROM alert_push_tokens WHERE account_id=$1 AND $2<>''",
	"identity":            "SELECT count(*) FROM identity_contributors c JOIN account_erasure_intents i ON i.contributor_id=c.id::text WHERE i.account_id=$1 AND c.id::text=$2 AND (c.status<>'deleted' OR i.completed_at IS NULL)",
}

func accountScopesHeld(t *testing.T, pool *pgxpool.Pool, n int) []string {
	t.Helper()
	held := []string{}
	for _, scope := range slices.Sorted(maps.Keys(accountScopeContent)) {
		var rows int
		if err := pool.QueryRow(t.Context(), accountScopeContent[scope], linkID(n, 1), linkID(n, 2)).Scan(&rows); err != nil {
			t.Fatal(scope, err)
		}
		if rows > 0 {
			held = append(held, scope)
		}
	}
	return held
}

// The real worker erases every part of a deleted account it can: one that keeps
// failing holds neither the others nor the identity, and only keeps the request
// open until it ends too.
func TestWorkerErasesTheOtherPartsOfAnAccountBesideAFailingOne(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const owner, other = 1, 2
	account, identity, station := linkID(owner, 1), linkID(owner, 2), linkID(owner, 3)
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-owner','deleted'),($2,'synthetic-other','active')`, account, linkID(other, 1))
	exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic Station')`, station)
	exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES($1,'synthetic-token')`, identity)
	exec(`INSERT INTO account_erasure_intents(account_id,contributor_id) VALUES($1,$2)`, account, identity)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,now(),'2000-01-01')`, account)
	exec(`INSERT INTO quality_reports(id,account_id,kind,station_id,fuel,occurred_on,symptom,body,revision,status,created_at,updated_at)
		VALUES(gen_random_uuid(),$1,'EXPERIENCE',$2,'ETHANOL',current_date,'OTHER','synthetic',1,'PENDING_REVIEW',now(),now())`, account, station)
	exec(`INSERT INTO feedback_comments(id,account_id,station_id,product,text) VALUES(gen_random_uuid(),$1,$2,'ETHANOL','synthetic')`, account, station)
	exec(`INSERT INTO forum_reports(id,account_id,target_type,target_id,reason,detail) VALUES(gen_random_uuid(),$1,'FORUM_POST',gen_random_uuid(),'OTHER','synthetic')`, account)
	exec(`INSERT INTO community_user_blocks(id,blocker_account_id,blocked_account_id,source_kind,created_at) VALUES(gen_random_uuid(),$1,$2,'FORUM_POST',now())`, account, linkID(other, 1))
	exec(`INSERT INTO profile_claims(id,account_id,station_id,role) VALUES(gen_random_uuid(),$1,$2,'manager')`, account, station)
	exec(`INSERT INTO station_suggestions(id,account_id,client_submission_id,proposal) VALUES(gen_random_uuid(),$1,'k1','{"DisplayName":"synthetic"}')`, account)
	exec(`INSERT INTO account_notifications(id,account_id,event_key,kind,payload,created_at,expires_at) VALUES(gen_random_uuid(),$1,'k1','synthetic.kind','{}',now(),now()+interval '1 day')`, account)
	exec(`INSERT INTO ledger_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,gen_random_uuid(),repeat('a',64),'{}')`, account)
	exec(`INSERT INTO alert_push_tokens(account_id,token) VALUES($1,'synthetic-token')`, account)
	if held := accountScopesHeld(t, pool, owner); len(held) != len(accountScopeContent) {
		t.Fatalf("seeded only %v", held)
	}
	exec(`CREATE FUNCTION synthetic_refusal() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''synthetic failure''; END'`)
	for _, table := range []string{"quality_reports", "ledger_operations"} {
		exec(`CREATE TRIGGER synthetic_refusal BEFORE DELETE ON ` + table + ` FOR EACH STATEMENT EXECUTE FUNCTION synthetic_refusal()`)
	}

	log := startWorker(t, workerLogin(t, pool))
	// passed waits for the end of the pass that claimed the due request.
	passed := func() (completed bool) {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			var ended bool
			if err := pool.QueryRow(ctx, `SELECT lease_nonce IS NULL AND next_attempt_at>'2001-01-01', completed_at IS NOT NULL
				FROM account_erasure_requests WHERE account_id=$1`, account).Scan(&ended, &completed); err != nil {
				t.Fatal(err)
			}
			if ended {
				return completed
			}
			if time.Now().After(deadline) {
				t.Fatalf("no erasure pass ended\n%s", log())
			}
		}
	}
	completed := passed()
	if held := accountScopesHeld(t, pool, owner); completed || !slices.Equal(held, []string{"ledger", "quality reports"}) {
		t.Fatalf("completed=%v beside two failing parts, with %v left\n%s", completed, held, log())
	}

	for _, table := range []string{"quality_reports", "ledger_operations"} {
		exec(`DROP TRIGGER synthetic_refusal ON ` + table)
	}
	exec(`UPDATE account_erasure_requests SET next_attempt_at='2000-01-01' WHERE account_id=$1`, account)
	if _, err := jobs.Enqueue(ctx, pool, "account-erasure-reconcile", []byte(`{"version":1}`), "synthetic-final-pass", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	completed = passed()
	if held := accountScopesHeld(t, pool, owner); !completed || len(held) != 0 {
		t.Fatalf("completed=%v with %v left\n%s", completed, held, log())
	}
}
