//go:build integration

package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	alertsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/jackc/pgx/v5"
)

// Evaluation, dispatch, rule changes and erasure run side by side with the real
// entitlement check, which locks the account: one lock order, so no deadlock
// (B-BR-PR33).
func TestAlertJobsAndOwnerChangesDoNotDeadlock(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const accounts, perAccount = 10, 10
	exec(`INSERT INTO directory_stations(id,display_name) SELECT md5('st'||g)::uuid,'Synthetic station' FROM generate_series(1,5) g`)
	exec(`INSERT INTO accounts(id,alias,status) SELECT md5('ac'||g)::uuid,'synthetic-'||g,'active' FROM generate_series(1,$1::int) g`, accounts)
	exec(`INSERT INTO entitlement_grants(id,account_id,tier,state,policy_version,start_at,reason)
SELECT gen_random_uuid(),id,'PRO','ACTIVE',1,now()-interval '1 hour','synthetic grant' FROM accounts`)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
SELECT md5('ob'||g)::uuid,'synthetic',g::text,md5('st'||g)::uuid,'ETHANOL','L',6000,'STANDARD','',now()-interval '1 hour','v1' FROM generate_series(1,5) g`)
	exec(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,representative_observation_id,anchor_received_at,expires_at,algorithm_version,policy_config_version)
SELECT station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,'AVAILABLE',id,received_at,received_at+interval '48 hours','a','p' FROM community_observations`)
	exec(`INSERT INTO alert_rules(account_id,rule_id,payload)
SELECT md5('ac'||a)::uuid,md5('ru'||a||'-'||r)::uuid,jsonb_build_object('predicates',jsonb_build_array(jsonb_build_object('kind','threshold','fuel','ETHANOL','unit','L','condition','STANDARD','source','community','threshold_milli',6200)),
'operator','AND','target',jsonb_build_object('station_ids',(SELECT jsonb_agg(md5('st'||g)::uuid) FROM generate_series(1,5) g)),
'schedule',jsonb_build_object('days',jsonb_build_array(0,1,2,3,4,5,6),'window_start','00:00','window_end','00:00','timezone','UTC','quiet_start','00:00','quiet_end','00:00','cooldown_hours',0))
FROM generate_series(1,$1::int) a, generate_series(1,$2::int) r`, accounts, perAccount)

	premium := subscriptionadapters.NewStore(pool)
	store := alertsadapters.NewStore(pool)
	store.Paid = alertEntitlement(premium.RequireAdminCapability)
	var owners []string
	rows, err := pool.Query(t.Context(), "SELECT id::text FROM accounts ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		owners = append(owners, id)
	}
	rows.Close()

	for round := range 5 {
		// Every round starts from candidates that wait.
		exec("DELETE FROM alert_inbox")
		if _, err = store.EvaluateDue(t.Context(), alertsapp.RuleCursor{}, time.Now(), time.Minute); err != nil {
			t.Fatal(err)
		}
		exec("DELETE FROM alert_inbox WHERE ctid IN (SELECT ctid FROM alert_inbox ORDER BY random() LIMIT 250)")
		var wg sync.WaitGroup
		wg.Go(func() {
			got, err := store.EvaluateDue(t.Context(), alertsapp.RuleCursor{}, time.Now(), time.Minute)
			if err != nil || got.Failed != 0 {
				t.Errorf("round %d evaluate: %+v %v", round, got, err)
			}
		})
		wg.Go(func() {
			for range 6 {
				if _, err := store.Dispatch(t.Context(), time.Now(), 25); err != nil {
					t.Errorf("round %d dispatch: %v", round, err)
					return
				}
			}
		})
		wg.Go(func() {
			for i, owner := range owners {
				var rule string
				var revision int64
				if err := pool.QueryRow(t.Context(), "SELECT rule_id::text,revision FROM alert_rules WHERE account_id=$1 AND NOT deleted ORDER BY rule_id LIMIT 1", owner).Scan(&rule, &revision); err != nil {
					continue
				}
				enabled := true
				if i%3 == 1 {
					if _, err := store.Apply(t.Context(), owner, alertsapp.Batch{Commands: []alertsapp.Command{{OperationID: newLockID(t, pool), RuleID: rule, Delete: true}}}); err != nil {
						t.Errorf("round %d delete: %v", round, err)
					}
				} else if i%2 == 0 {
					if _, err := store.Apply(t.Context(), owner, alertsapp.Batch{Commands: []alertsapp.Command{{OperationID: newLockID(t, pool), RuleID: rule, ExpectedRevision: revision, Enabled: &enabled}}}); err != nil {
						t.Errorf("round %d apply: %v", round, err)
					}
				} else if round == 4 {
					if err := store.EraseAll(t.Context(), owner); err != nil {
						t.Errorf("round %d erase: %v", round, err)
					}
				}
			}
		})
		wg.Wait()
		if t.Failed() {
			break
		}
	}
}

func newLockID(t *testing.T, pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(t.Context(), "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		t.Error(err)
	}
	return id
}

// B-BR-PR35: the check the scan makes does not wait for the account lock.
func TestAlertScanEntitlementTakesNoAccountLock(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	const account = "00000000-0000-4000-8000-000000000001"
	if _, err := pool.Exec(t.Context(), "INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic','active')", account); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(t.Context()) }()
	if _, err = holder.Exec(t.Context(), "SELECT 1 FROM accounts FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	premium := subscriptionadapters.NewStore(pool)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for name, check := range map[string]capabilityCheck{"admin": premium.PeekAdminCapability, "paid": premium.PeekCapability} {
		tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		if err = alertEntitlement(check)(ctx, tx, account); !errors.Is(err, alertsadapters.ErrNotEntitled) {
			t.Errorf("%s: %v", name, err)
		}
		_ = tx.Rollback(ctx)
	}
}
