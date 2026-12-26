//go:build integration

package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
)

type objectFunc func(key string) ([]byte, error)

func (f objectFunc) Get(_ context.Context, key string) ([]byte, error) { return f(key) }

// The review of the team reads a photo only while its copy lives, and only the
// bytes that were stored (B-BR-COIN-11).
func TestCapturePhoto_COIN11(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	const capture, session, object, key = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000003", "f/synthetic"
	photo := []byte("synthetic sanitized jpeg")
	sum := sha256.Sum256(photo)
	digest := hex.EncodeToString(sum[:])
	exec(`INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,expires_at,policy_version)
		VALUES($1,'token','client','image/jpeg',1,'x','q/x','READY',now()+interval '1 hour','v1')`, session)
	exec(`INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,bound_capture_id,created_at) VALUES($1,$2,$3,'x',$4,1,1,1,$5,now())`, object, session, key, digest, capture)
	exec(`INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at) VALUES($1,$2,$3,'READY',now()+interval '1 hour')`, key, session, digest)
	reads, stored, failure := 0, photo, error(nil)
	photos := CapturePhotos{Pool: pool, Objects: objectFunc(func(asked string) ([]byte, error) {
		if reads++; asked != key {
			t.Errorf("asked for %q", asked)
		}
		return stored, failure
	})}
	if got, err := photos.CapturePhoto(ctx, capture); err != nil || string(got) != string(photo) {
		t.Fatalf("%q %v", got, err)
	}
	stored = []byte("another photo")
	if got, err := photos.CapturePhoto(ctx, capture); !errors.Is(err, ErrPhotoUnverified) || got != nil {
		t.Fatalf("changed bytes: %q %v", got, err)
	}
	stored, failure = nil, errors.New("synthetic outage")
	if _, err := photos.CapturePhoto(ctx, capture); !errors.Is(err, failure) {
		t.Fatalf("outage: %v", err)
	}
	reads = 0
	for name, change := range map[string][2]string{
		"past the deadline": {`UPDATE evidence_final_outputs SET deadline_at=now()-interval '1 second'`, `UPDATE evidence_final_outputs SET deadline_at=now()+interval '1 hour'`},
		"deleted":           {`UPDATE evidence_objects SET final_deleted_at=now()`, `UPDATE evidence_objects SET final_deleted_at=NULL`},
		"without a record":  {`UPDATE evidence_final_outputs SET final_key='f/gone'`, `UPDATE evidence_final_outputs SET final_key='` + key + `'`},
	} {
		exec(change[0])
		if _, err := photos.CapturePhoto(ctx, capture); !errors.Is(err, ErrPhotoGone) || reads != 0 {
			t.Errorf("%s: %v after %d reads", name, err, reads)
		}
		exec(change[1])
	}
	for _, missing := range []string{"", "x", session} {
		if _, err := photos.CapturePhoto(ctx, missing); !errors.Is(err, ErrPhotoGone) {
			t.Errorf("%q: %v", missing, err)
		}
	}
	// The cleanup may delete the bytes between the two steps.
	photos.Objects = objectFunc(func(string) ([]byte, error) {
		exec(`UPDATE evidence_objects SET final_deleted_at=now()`)
		return nil, errors.New("synthetic 404")
	})
	if _, err := photos.CapturePhoto(ctx, capture); !errors.Is(err, ErrPhotoGone) {
		t.Fatalf("lost race: %v", err)
	}
}
