//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	accountapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	alertsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
)

// B-BR-PR12a: an account is deleted while a fan-out and a dispatch run for it.
// Both wait for the deletion and then write nothing of it, the worker's erasure
// removes what it had, and another account keeps its alerts.
func TestAccountDeletedDuringFanOutAndDispatchLeavesNothing(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const (
		gone, kept = "30000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000002"
		station    = "10000000-0000-4000-8000-000000000001"
		payload    = `{"predicates":[{"kind":"threshold","fuel":"ETHANOL","unit":"L","condition":"STANDARD","source":"community","threshold_milli":6200}],` +
			`"operator":"AND","target":{"station_ids":["` + station + `"]},` +
			`"schedule":{"days":[0,1,2,3,4,5,6],"window_start":"00:00","window_end":"00:00","timezone":"UTC","quiet_start":"00:00","quiet_end":"00:00","cooldown_hours":0}}`
	)
	exec("INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic station')", station)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
VALUES('20000000-0000-4000-8000-000000000001','synthetic','synthetic-1',$1,'ETHANOL','L',6000,'STANDARD','',now()-interval '1 hour','v1')`, station)
	exec(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,representative_observation_id,anchor_received_at,expires_at,algorithm_version,policy_config_version)
SELECT station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,'AVAILABLE',id,received_at,received_at+interval '48 hours','a','p' FROM community_observations`)
	premium := subscriptionadapters.NewStore(pool)
	store := alertsadapters.NewStore(pool)
	store.Paid = alertEntitlement(premium.RequireAdminCapability)
	store.Entitled = alertEntitlement(premium.PeekAdminCapability)
	for _, account := range []string{gone, kept} {
		exec("INSERT INTO accounts(id,alias,status) VALUES($1::uuid,'synthetic-'||$1,'active')", account)
		exec(`INSERT INTO entitlement_grants(id,account_id,tier,state,policy_version,start_at,reason)
VALUES(gen_random_uuid(),$1,'PRO','ACTIVE',1,now()-interval '1 hour','synthetic grant')`, account)
		exec("INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,$1,$2)", account, payload)
		exec("INSERT INTO alert_push_tokens(account_id,token) VALUES($1,'synthetic-token')", account)
		exec("INSERT INTO alert_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,$1,repeat('a',64),'{}')", account)
	}
	pass := func() alertsapp.ScanResult {
		t.Helper()
		got, err := store.EvaluateDue(t.Context(), alertsapp.RuleCursor{}, time.Now(), time.Minute)
		if err != nil || got.Failed != 0 {
			t.Errorf("fan-out: %+v %v", got, err)
		}
		return got
	}
	// One candidate of each waits for dispatch; a second rule is new to the
	// next fan-out.
	pass()
	for _, account := range []string{gone, kept} {
		exec("INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,gen_random_uuid(),$2)", account, payload)
	}
	content := func(account string) (n int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM alert_rules WHERE account_id=$1 AND (NOT deleted OR payload<>'{}'))
+(SELECT count(*) FROM alert_inbox WHERE account_id=$1)+(SELECT count(*) FROM alert_operations WHERE account_id=$1)
+(SELECT count(*) FROM alert_push_tokens WHERE account_id=$1)`, account).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	inbox := func() (rows string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT string_agg(a::text,';' ORDER BY inbox_id) FROM alert_inbox a WHERE account_id=$1", gone).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := inbox()

	deletion, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = deletion.Rollback(context.Background()) }()
	if _, err = deletion.Exec(t.Context(), "UPDATE accounts SET status='deleted' WHERE id=$1", gone); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	go func() { pass(); done <- struct{}{} }()
	go func() {
		defer func() { done <- struct{}{} }()
		if _, err := store.Dispatch(t.Context(), time.Now(), 25); err != nil {
			t.Error("dispatch", err)
		}
	}()
	for waiting, deadline := 0, time.Now().Add(20*time.Second); waiting < 2; time.Sleep(10 * time.Millisecond) {
		if err = pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the jobs did not wait for the deletion", waiting)
		}
	}
	if err = deletion.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-done
	<-done
	if after := inbox(); after != before {
		t.Errorf("written after the deletion:\n%s\n%s", before, after)
	}

	if err = eraseAccountPrivateData(pool)(t.Context(), accountapp.ErasureClaim{AccountID: gone, RequestedAt: privateErasureRuleSince}); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, err = store.Dispatch(t.Context(), time.Now(), 25); err != nil {
		t.Fatal(err)
	}
	if n := content(gone); n != 0 {
		t.Error("left of the deleted account", n)
	}
	var delivered int
	if err = pool.QueryRow(t.Context(), "SELECT count(*) FROM alert_inbox WHERE account_id=$1 AND status='dispatched'", kept).Scan(&delivered); err != nil {
		t.Fatal(err)
	}
	// Two rules, one receipt and one token, and what the inbox holds of them.
	if delivered < 1 || content(kept) < 4+delivered {
		t.Error("the other account lost alerts", delivered, content(kept))
	}
}
