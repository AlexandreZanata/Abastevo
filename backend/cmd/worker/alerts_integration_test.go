//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	alertsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters/jobs"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// The composed handlers take a saved rule to the inbox of a subscriber only.
func TestAlertHandlersFillTheInboxOfASubscriber(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const (
		station, observation = "10000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000001"
		paying, lapsed       = "30000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000002"
		payload              = `{"predicates":[{"kind":"threshold","fuel":"ETHANOL","unit":"L","condition":"STANDARD","source":"community","threshold_milli":6200}],` +
			`"operator":"AND","target":{"station_ids":["` + station + `"]},` +
			`"schedule":{"days":[0,1,2,3,4,5,6],"window_start":"00:00","window_end":"00:00","timezone":"UTC","quiet_start":"00:00","quiet_end":"00:00","cooldown_hours":0}}`
	)
	exec("INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic station')", station)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
VALUES($1,'synthetic','synthetic-1',$2,'ETHANOL','L',6000,'STANDARD','',now()-interval '1 hour','v1')`, observation, station)
	exec(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,representative_observation_id,anchor_received_at,expires_at,algorithm_version,policy_config_version)
SELECT station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,'AVAILABLE',id,received_at,received_at+interval '48 hours','a','p' FROM community_observations`)
	for _, account := range []string{paying, lapsed} {
		exec("INSERT INTO accounts(id,alias,status) VALUES($1::uuid,'synthetic-'||$1,'active')", account)
		exec("INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,$1,$2)", account, payload)
	}
	exec(`INSERT INTO entitlement_grants(id,account_id,tier,state,policy_version,start_at,reason)
VALUES(gen_random_uuid(),$1,'PRO','ACTIVE',1,now()-interval '1 hour','synthetic grant')`, paying)
	handlers := map[string]jobs.Handler{}
	premium := subscriptionadapters.NewStore(pool)
	logger, _ := testLogger(t)
	registerAlerts(handlers, true, pool, alertEntitlement(premium.RequireAdminCapability), alertEntitlement(premium.PeekAdminCapability), logger)
	for _, kind := range []string{alertsjobs.EvaluateKind, alertsjobs.DispatchKind} {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		if err := handlers[kind].Handle(ctx, jobs.Job{Kind: kind}); err != nil {
			t.Fatal(err)
		}
		cancel()
	}
	var mine, theirs int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE account_id=$1 AND status='dispatched'), count(*) FILTER (WHERE account_id=$2) FROM alert_inbox`, paying, lapsed).Scan(&mine, &theirs); err != nil {
		t.Fatal(err)
	}
	if mine != 1 || theirs != 0 {
		t.Fatalf("subscriber %d, lapsed %d", mine, theirs)
	}
}
