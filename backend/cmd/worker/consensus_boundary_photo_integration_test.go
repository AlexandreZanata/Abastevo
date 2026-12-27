//go:build integration

package main

import (
	"testing"
	"time"
)

// GIVEN a price that two people support with a validated photo, WHEN the photo
// is deleted at the end of its 24 hours and the sweep recomputes the price,
// THEN its confidence is still MEDIUM: the photo was validated all the same.
func TestBoundarySweepKeepsTheConfidenceOfADeletedPhoto(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	station, price, session, photo := linkID(1, 1), linkID(1, 2), linkID(1, 3), linkID(1, 4)
	exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic Station')`, station)
	exec(`INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,policy_version,quarantine_deleted_at)
		VALUES($1,'tok-author','synthetic','image/jpeg',10,repeat('a',64),'q/synthetic','READY',now()-interval '25 hours',now()-interval '1 hour','evidence-v1',now()-interval '24 hours')`, session)
	exec(`INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,created_at,received_at,final_deleted_at)
		VALUES($1,$2,'f/synthetic',repeat('a',64),repeat('b',64),10,10,7,now()-interval '25 hours',now()-interval '25 hours',now()-interval '3 hours')`, photo, session)
	exec(`INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at,purged_at)
		VALUES('f/synthetic',$1,repeat('b',64),'PURGED',now()-interval '1 hour',now()-interval '3 hours')`, session)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,evidence_id,received_at,policy_version)
		VALUES($1,'tok-author','synthetic',$2,'GASOLINE_REGULAR','L',5999,'STANDARD','STANDARD',$3,now()-interval '25 hours','community-v1')`, price, station, photo)
	exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES(gen_random_uuid(),$1,1,'VALIDATED','community-v1')`, price)
	exec(`INSERT INTO community_confirmations(id,observation_id,contributor_ref,client_submission_id,received_at,policy_version)
		VALUES(gen_random_uuid(),$1,'tok-second','synthetic',now()-interval '25 hours','community-v1')`, price)
	exec(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,confidence,representative_observation_id,
			independent_supporters,confirmation_count,anchor_received_at,expires_at,next_recompute_at,algorithm_version,policy_config_version)
		VALUES($1,'GASOLINE_REGULAR','L','STANDARD','STANDARD',5999,'AVAILABLE','MEDIUM',$2,2,1,now()-interval '25 hours',now()+interval '23 hours',now()-interval '1 hour',
			'consensus-community-v2','consensus-community-v2')`, station, price)

	log := startWorker(t, workerLogin(t, pool))
	var version, supporters int
	var confidence string
	for deadline := time.Now().Add(60 * time.Second); version < 2; time.Sleep(100 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT projection_version,independent_supporters,confidence FROM community_current_prices WHERE station_id=$1`, station).
			Scan(&version, &supporters, &confidence); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the price was not recomputed\n%s", log())
		}
	}
	if supporters != 2 || confidence != "MEDIUM" {
		t.Errorf("recomputed with %d supporters and %s confidence, want 2 and MEDIUM", supporters, confidence)
	}
}
