//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/claimdocuments"
	dbstationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	stationpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	stationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// failingDocuments is a storage that refuses to delete.
type failingDocuments struct{ claimdocuments.Storage }

func (failingDocuments) Delete(context.Context, string) error {
	return errors.New("synthetic storage failure")
}

// B-BR-BO-38: deleting an account ends what it asked for and held, and the
// next pass of the private storage sweep removes its documents. A document
// whose time is not over stays, and a failed deletion fails the pass and is
// tried again.
func TestDeletedAccountLosesItsStationDocuments(t *testing.T) {
	if os.Getenv("ANPFUEL_TEST_STORAGE_ENDPOINT") == "" {
		t.Skip("needs the private object storage of the integration job")
	}
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	storage := claimdocuments.Storage{Config: &config.R2Config{
		Endpoint: os.Getenv("ANPFUEL_TEST_STORAGE_ENDPOINT"), Bucket: os.Getenv("ANPFUEL_TEST_STORAGE_BUCKET"),
		Region: os.Getenv("ANPFUEL_TEST_STORAGE_REGION"), AccessKeyID: os.Getenv("ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY"),
	}}
	const deleted, kept = "00000000-0000-4000-8000-0000000000d1", "00000000-0000-4000-8000-0000000000d2"
	keys := map[string]string{}
	for i, account := range []string{deleted, kept} {
		var station, claim string
		if err := pool.QueryRow(ctx, `INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status)
			VALUES (gen_random_uuid(),'Posto Sintético','{}','5103403','MT','ACTIVE') RETURNING id::text`).Scan(&station); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES ($1,$2,'active')`, account, []string{"synthetic-deleted", "synthetic-kept"}[i]); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state,policy_version)
			VALUES (gen_random_uuid(),$1,$2,'11222333000181','registry','administrator','profile.edit','in_review','profile-v1') RETURNING id::text`, account, station).Scan(&claim); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(claim))
		digest := hex.EncodeToString(sum[:])
		keys[account] = "claims/" + claim + "/" + digest + ".pdf"
		if err := storage.Put(ctx, keys[account], []byte("%PDF-1.4 synthetic "+claim)); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `WITH d AS (INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,state,expires_at)
				VALUES (gen_random_uuid(),$1,$2,$2,'synthetic','consumed',now()+interval '15 minutes') RETURNING id)
			INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at)
			SELECT gen_random_uuid(),$1,d.id,$2,40,'scan',$3,now()+interval '24 hours' FROM d`, claim, digest, keys[account]); err != nil {
			t.Fatal(err)
		}
	}
	documents := stationapp.ProofPorts{Proofs: stationpg.ProofStore{Q: dbstationprofile.New(pool)}, Bytes: storage, Clock: time.Now}
	passed := func(context.Context) (evidenceapp.SweepReport, error) {
		return evidenceapp.SweepReport{HealthKnown: true}, nil
	}
	stored := func(account string) bool {
		t.Helper()
		body, err := storage.Get(ctx, keys[account])
		return err == nil && len(body) > 0
	}

	if _, err := withStationDocuments(passed, documents)(ctx); err != nil || !stored(deleted) || !stored(kept) {
		t.Fatalf("documents left before their time: %v", err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return stationpg.EraseAccount(ctx, tx, deleted) }); err != nil {
		t.Fatal(err)
	}
	broken := documents
	broken.Bytes = failingDocuments{storage}
	if report, err := withStationDocuments(passed, broken)(ctx); err == nil || !report.HealthKnown || !stored(deleted) {
		t.Fatalf("a failed deletion passed as success: %+v %v", report, err)
	}
	for range 2 { // a repeated pass changes nothing more
		if _, err := withStationDocuments(passed, documents)(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if stored(deleted) || !stored(kept) {
		t.Fatalf("deleted account keeps its document: %t; other account lost its own: %t", stored(deleted), !stored(kept))
	}
	var state, proof, other string
	if err := pool.QueryRow(ctx, `SELECT (SELECT state FROM profile_claims WHERE account_id=$1),
		(SELECT p.status FROM claim_proofs p JOIN profile_claims c ON c.id=p.claim_id WHERE c.account_id=$1),
		(SELECT p.status FROM claim_proofs p JOIN profile_claims c ON c.id=p.claim_id WHERE c.account_id=$2)`, deleted, kept).Scan(&state, &proof, &other); err != nil {
		t.Fatal(err)
	}
	if state != "cancelled" || proof != "expired" || other != "received" {
		t.Fatalf("claim=%s proof=%s other=%s", state, proof, other)
	}
}

func TestSweepRunsWithoutPrivateStorage(t *testing.T) {
	want := errors.New("synthetic sweep failure")
	sweep := withStationDocuments(func(context.Context) (evidenceapp.SweepReport, error) {
		return evidenceapp.SweepReport{FinalsDeleted: 3}, want
	}, stationapp.ProofPorts{})
	if report, err := sweep(t.Context()); !errors.Is(err, want) || report.FinalsDeleted != 3 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

// BR-CLAIM-036: the same pass erases the challenges that ended a day ago
// without a document, also on a server without private storage, and a failure
// fails the pass.
func TestSweepErasesUnusedStationChallenges(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	if _, err := pool.Exec(t.Context(), `WITH s AS (INSERT INTO directory_stations(id,display_name) VALUES (gen_random_uuid(),'Posto Sintético') RETURNING id),
		c AS (INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state,policy_version)
			SELECT gen_random_uuid(),gen_random_uuid(),s.id,'11222333000181','registry','manager','profile.edit','draft','profile-v1' FROM s, generate_series(1,2) RETURNING id)
		INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,expires_at)
		SELECT gen_random_uuid(),id,id::text,id::text,'synthetic',now()-make_interval(hours=>22+(row_number() OVER ())::int) FROM c`); err != nil {
		t.Fatal(err)
	}
	documents := stationapp.ProofPorts{Proofs: stationpg.ProofStore{Q: dbstationprofile.New(pool)}}
	passed := func(context.Context) (evidenceapp.SweepReport, error) {
		return evidenceapp.SweepReport{HealthKnown: true}, nil
	}
	for range 2 {
		if _, err := withStationDocuments(passed, documents)(t.Context()); err != nil {
			t.Fatal(err)
		}
		var left string
		if err := pool.QueryRow(t.Context(), `SELECT string_agg(state||' '||declaration, ',' ORDER BY expires_at) FROM claim_declarations`).Scan(&left); err != nil || left != "expired ,active synthetic" {
			t.Fatalf("challenges %q, %v", left, err)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := withStationDocuments(passed, documents)(gone); err == nil {
		t.Fatal("a failed erasure passed as success")
	}
}
