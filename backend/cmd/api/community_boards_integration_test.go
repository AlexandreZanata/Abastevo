//go:build integration

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// TestAnErasedAccountLeavesTheRankingAtOnce runs the composed API with its
// shared cache: the ranking is held in memory, and the erasure that this
// process accepts must be visible in the very next read.
func TestAnErasedAccountLeavesTheRankingAtOnce(t *testing.T) {
	f := orgtest.New(t)
	h, _ := startAPIProcess(t, f.AdminDSN, "ANPFUEL_PUBLIC_CACHE_MB=8")
	ctx := context.Background()
	key := h.enroll(newAPIKey(t))
	raw, _ := json.Marshal(map[string]string{"username": "rankeddriver"})
	created := h.call(h.req("POST", "/v1/accounts/keys", raw), 201)
	raw, _ = json.Marshal(map[string]string{"account_key": created["account_key"].(string)})
	logged := h.call(h.req("POST", "/v1/accounts/keys/login", raw), 200)
	session := logged["session"].(map[string]any)
	proof, _ := json.Marshal(map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]})
	account := logged["account"].(map[string]any)["account_id"].(string)

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.Admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const station, observation = "c0000000-0000-4000-8000-000000000001", "c0000000-0000-4000-8000-000000000002"
	exec("INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", account, key.contributor, key.fp)
	exec("UPDATE identity_contributors SET attribution_token=COALESCE(attribution_token,'synthetic-ranked') WHERE id::text=$1", key.contributor)
	exec("INSERT INTO directory_stations(id,display_name,state,municipality_code) VALUES($1,'Synthetic station','SP','3550308')", station)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
		SELECT $1,attribution_token,'synthetic-ranking',$2,'ETHANOL','L',4000,'STANDARD','',now(),'v1' FROM identity_contributors WHERE id::text=$3`, observation, station, key.contributor)
	exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
		VALUES(gen_random_uuid(),$1,1,'VALIDATED','v1')`, observation)

	ranking := func() string {
		t.Helper()
		req := h.req("GET", "/v1/community/drivers/ranking", nil)
		req.Header.Set("Cache-Control", "no-store") // what installed apps send
		resp, err := h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%d %v %s: %v", resp.StatusCode, resp.Header, body, err)
		}
		return string(body)
	}
	var alias string
	if err := f.Admin.QueryRow(ctx, "SELECT alias FROM community_driver_aliases WHERE account_id=$1", account).Scan(&alias); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ranking(), alias) {
		t.Fatal("the driver is not ranked")
	}
	// Proof that the answer is held: a change behind the API's back stays
	// unseen until the lifetime ends.
	exec("UPDATE community_observations SET hidden_at=now() WHERE id=$1", observation)
	if !strings.Contains(ranking(), alias) {
		t.Fatal("the ranking ran again within its lifetime")
	}
	exec("UPDATE community_observations SET hidden_at=NULL WHERE id=$1", observation)

	h.call(h.req("POST", "/v1/accounts/deletion", proof), 200)
	if body := ranking(); strings.Contains(body, alias) {
		t.Fatalf("an erased account is still ranked: %s", body)
	}
}
