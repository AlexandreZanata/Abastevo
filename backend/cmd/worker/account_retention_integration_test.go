//go:build integration

package main

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func linkID(owner, kind int) string {
	return fmt.Sprintf("%08d-0000-4000-8000-%012d", owner, kind)
}

// seedCloudDevice registers a phone that synced as the account and the identity
// numbered so, under a session it opened.
func seedCloudDevice(t *testing.T, pool *pgxpool.Pool, account, identity int, revoked string) {
	t.Helper()
	sql := strings.NewReplacer("{A}", linkID(account, 1), "{C}", linkID(identity, 2), "{F}", linkID(account, 8), "{K}", linkID(identity, 9),
		"{D}", linkID(account, 10), "{T}", revoked).Replace(`
INSERT INTO account_session_families(id,account_id,refresh_salt,refresh_hash,access_salt,access_hash,access_expires,issued_at,revoked_at)
 VALUES('{F}','{A}','s','h','s','h',now(),now(),{T});
INSERT INTO identity_keys(id,contributor_id,algorithm,public_jwk,fingerprint) VALUES('{K}','{C}','ecdsa-p256-sha512','{}','synthetic-{K}');
INSERT INTO cloud_devices(id,account_id,family_id,contributor_id,key_id,origin,revoked_at) VALUES('{D}','{A}','{F}','{C}','{K}','test.invalid',{T});`)
	if _, err := pool.Exec(t.Context(), sql, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
}

// seedErasedIdentity leaves what a finished account deletion leaves: account
// and identity number n, erased so many days ago.
func seedErasedIdentity(t *testing.T, pool *pgxpool.Pool, n, days int) {
	t.Helper()
	sql := strings.NewReplacer("{A}", linkID(n, 1), "{C}", linkID(n, 2), "{R}", linkID(n, 3), "{X}", linkID(n, 4), "{Y}", linkID(n, 5),
		"{T}", fmt.Sprintf("(now() - interval '%d days')", days)).Replace(`
INSERT INTO accounts(id,alias,status) VALUES('{A}','synthetic-{A}','deleted');
INSERT INTO identity_contributors(id,status,deleted_at) VALUES('{C}','deleted',{T});
INSERT INTO account_binding_audit(id,account_id,contributor_id,action,occurred_at)
 VALUES('{X}','{A}','{C}','bind',{T} - interval '300 days'),('{Y}','{A}','{C}','unbind',{T});
INSERT INTO account_erasure_intents(account_id,contributor_id,created_at,completed_at) VALUES('{A}','{C}',{T},{T});
INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at,completed_at) VALUES('{A}',{T},{T},{T});
INSERT INTO privacy_requests(id,contributor_id,contributor_ref,client_submission_id,type,status,requested_at,ready_at,completed_at,policy_version)
 VALUES('{R}','{C}','tok-{C}','account-erasure:{A}:{C}','DELETION','READY',{T},{T},{T},'synthetic');`)
	if _, err := pool.Exec(t.Context(), sql, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	seedCloudDevice(t, pool, n, n, "now()")
}

// identityLinks counts, table by table, the rows that name the account or the
// identity number n.
func identityLinks(t *testing.T, pool *pgxpool.Pool, n int) map[string]int {
	t.Helper()
	left := map[string]int{}
	for table, where := range map[string]string{
		"account_binding_audit":    "account_id::text=$1 OR contributor_id=$2",
		"account_erasure_intents":  "account_id::text=$1 OR contributor_id=$2",
		"account_erasure_requests": "account_id::text=$1 AND $2<>''",
		"cloud_devices":            "account_id::text=$1 OR contributor_id::text=$2",
		"privacy_requests":         "strpos(contributor_id||contributor_ref||client_submission_id,$1)+strpos(contributor_id||contributor_ref||client_submission_id,$2)>0",
	} {
		var rows int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE "+where, linkID(n, 1), linkID(n, 2)).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows > 0 {
			left[table] = rows
		}
	}
	return left
}

// The real worker ends what a deleted account leaves behind: the pass of the
// deletion closes and empties what it proposed about stations, and the daily
// retention removes the history of an identity 35 days after its erasure, with
// the sessions and the sign-in nonces past their period. The history of an
// identity still in use stays whatever its age, and so does an erasure that
// ended before the rule.
func TestWorkerRemovesTheLinksOfErasedIdentities(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const due, recent, beforeRule, earlier, holder, author = 1, 2, 3, 4, 5, 6
	seedErasedIdentity(t, pool, due, 40)
	seedErasedIdentity(t, pool, recent, 30)
	seedErasedIdentity(t, pool, beforeRule, 90)
	// One account held the identity a year ago and another one holds it now.
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-earlier','active'),($2,'synthetic-holder','active'),($3,'synthetic-author','deleted')`,
		linkID(earlier, 1), linkID(holder, 1), linkID(author, 1))
	exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES($1,'synthetic-token')`, linkID(earlier, 2))
	exec(`INSERT INTO account_binding_audit(id,account_id,contributor_id,action,occurred_at)
		VALUES($1,$3,$5,'bind',now()-interval '400 days'),($2,$3,$5,'unbind',now()-interval '300 days'),(gen_random_uuid(),$4,$5,'bind',now()-interval '299 days')`,
		linkID(earlier, 4), linkID(earlier, 5), linkID(earlier, 1), linkID(holder, 1), linkID(earlier, 2))
	exec(`INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,'synthetic')`, linkID(holder, 1), linkID(earlier, 2))
	seedCloudDevice(t, pool, holder, earlier, "NULL")

	exec(`INSERT INTO account_session_families(id,account_id,refresh_salt,refresh_hash,access_salt,access_hash,access_expires,issued_at)
		VALUES($1,$3,'s','h','s','h',now(),now()-interval '38 days'),($2,$3,'s','h','s','h',now(),now()-interval '36 days')`,
		linkID(holder, 6), linkID(holder, 7), linkID(holder, 1))
	exec(`INSERT INTO account_oidc_nonces(nonce,consumed_at) VALUES('synthetic-old',now()-interval '8 days'),('synthetic-new',now()-interval '6 days')`)

	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,now(),'2000-01-01')`, linkID(author, 1))
	exec(`INSERT INTO station_suggestions(id,account_id,client_submission_id,proposal,evidence_ref) VALUES($1,$2,'k1','{"DisplayName":"synthetic"}','synthetic-evidence')`,
		linkID(author, 2), linkID(author, 1))
	exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic Station')`, linkID(author, 3))
	exec(`INSERT INTO station_corrections(id,station_id,account_id,field,proposed_value,note,evidence_ref,client_submission_id)
		VALUES($1,$2,$3,'brand','{"value":"synthetic"}','synthetic note','synthetic-evidence','k1')`, linkID(author, 4), linkID(author, 3), linkID(author, 1))

	log := startWorker(t, workerLogin(t, pool), "ANPFUEL_WORKER_ACCOUNT_RETENTION_SINCE="+time.Now().AddDate(0, 0, -60).UTC().Format(time.RFC3339))
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		var ended bool
		if err := pool.QueryRow(ctx, `SELECT completed_at IS NOT NULL FROM account_erasure_requests WHERE account_id=$1`, linkID(author, 1)).Scan(&ended); err != nil {
			t.Fatal(err)
		}
		if ended && bytes.Contains(log(), []byte("retention sweep")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("erasure ended=%v\n%s", ended, log())
		}
	}

	if left := identityLinks(t, pool, due); len(left) != 0 {
		t.Errorf("40 days after the erasure the account still leads to the identity: %v", left)
	}
	var receipts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM privacy_requests WHERE id=$1 AND type='DELETION' AND status='READY' AND completed_at IS NOT NULL`, linkID(due, 3)).Scan(&receipts); err != nil || receipts != 1 {
		t.Errorf("receipts of the erased identity: %d %v", receipts, err)
	}
	whole := map[string]int{"account_binding_audit": 2, "account_erasure_intents": 1, "account_erasure_requests": 1, "cloud_devices": 1, "privacy_requests": 1}
	for name, n := range map[string]int{"30 days after the erasure": recent, "an erasure older than the rule": beforeRule} {
		if left := identityLinks(t, pool, n); !maps.Equal(left, whole) {
			t.Errorf("%s: %v", name, left)
		}
	}
	if left := identityLinks(t, pool, earlier); left["account_binding_audit"] != 3 || left["cloud_devices"] != 1 {
		t.Errorf("the history of an identity in use: %v", left)
	}

	names := func(sql string, args ...any) (out []string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The revoked session of a deleted account still says so to an app that holds it.
	if got := names(`SELECT array_agg(id::text ORDER BY id) FROM account_session_families`); !slices.Equal(got, []string{
		linkID(due, 8), linkID(recent, 8), linkID(beforeRule, 8), linkID(holder, 7), linkID(holder, 8)}) {
		t.Errorf("sessions left: %v", got)
	}
	if got := names(`SELECT array_agg(nonce) FROM account_oidc_nonces`); !slices.Equal(got, []string{"synthetic-new"}) {
		t.Errorf("nonces left: %v", got)
	}
	for _, table := range []string{"station_suggestions", "station_corrections"} {
		if got := names(`SELECT array_agg(r::text) FROM `+table+` r WHERE strpos(r::text,$1)>0 OR strpos(r::text,'synthetic')>0 OR strpos(r::text,'pending')>0`, linkID(author, 1)); len(got) != 0 {
			t.Errorf("%s of the deleted account: %v", table, got)
		}
	}
	if bytes.Contains(log(), []byte(linkID(due, 2))) || bytes.Contains(log(), []byte(linkID(due, 1))) {
		t.Error("the worker log names an account or an identity")
	}
}
