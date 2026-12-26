//go:build integration

package main

import (
	"bytes"
	"slices"
	"testing"
	"time"
)

// The daily retention of the real worker, with the login of the service, ends
// the record of a repeated photo after twelve months (B-BR-C03) and says only
// how many left.
func TestWorkerEndsThePhotoRegistryAfterTwelveMonths(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	const session = "00000000-0000-4000-8000-0000000000c3"
	if _, err := pool.Exec(ctx, `INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,quarantine_deleted_at,policy_version)
		VALUES($1,'synthetic','c3','image/jpeg',1,'x','q/synthetic','EXPIRED',now()-interval '2 years',now()-interval '2 years',now(),'v1')`, session); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at,created_at,purged_at)
		SELECT 'f/synthetic-'||name,$1,'','PURGED',born+interval '24 hours',born,born+interval '22 hours'
		FROM (VALUES('ended',now()-interval '12 months 2 days'),('running',now()-interval '11 months')) x(name,born)`, session); err != nil {
		t.Fatal(err)
	}
	log := startWorker(t, workerLogin(t, pool))
	for deadline := time.Now().Add(60 * time.Second); !bytes.Contains(log(), []byte("retention sweep")); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no daily retention in 60 s:\n%s", log())
		}
	}
	var left []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(final_key) FROM evidence_final_outputs`).Scan(&left); err != nil || !slices.Equal(left, []string{"f/synthetic-running"}) {
		t.Errorf("records left: %v %v", left, err)
	}
	// The upload record stays without the code of its photo.
	var claim string
	if err := pool.QueryRow(ctx, `SELECT claimed_sha256 FROM evidence_sessions WHERE id=$1`, session).Scan(&claim); err != nil || claim != "" {
		t.Errorf("code left in the upload record: %q %v", claim, err)
	}
	if !bytes.Contains(log(), []byte(`"photo-claims/purged":1`)) {
		t.Errorf("the run does not count the upload records:\n%s", log())
	}
	if !bytes.Contains(log(), []byte(`"photo-registry/purged":1`)) || bytes.Contains(log(), []byte("f/synthetic")) {
		t.Errorf("the report of the run:\n%s", log())
	}
}
