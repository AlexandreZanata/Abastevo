//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

func contributorSession(t *testing.T, contributor string) domain.Session {
	t.Helper()
	sess := testSession(newUUIDv4must(t), newUUIDv4must(t))
	sess.ContributorRef = contributor
	return sess
}

// storedPhoto leaves one verified photo whose original is gone and whose
// sanitized copy only waits for its scheduled deletion.
func storedPhoto(t *testing.T, trusted *Store, pool *pgxpool.Pool, contributor string) ObjectData {
	t.Helper()
	ctx := context.Background()
	sess := contributorSession(t, contributor)
	if _, _, err := trusted.ReserveSession(ctx, sess, openBudget()); err != nil {
		t.Fatal(err)
	}
	var queued [][]byte
	if err := trusted.CompleteSession(ctx, sess.ID, enqueueStub(&queued)); err != nil {
		t.Fatal(err)
	}
	obj := testObject(sess.ID)
	if _, err := trusted.RecordVerified(ctx, sess.ID, obj); err != nil {
		t.Fatal(err)
	}
	if err := trusted.MarkQuarantineDeleted(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	return obj
}

// The live deployment says ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS=4 and a release
// never changes its environment, so the release itself must open the places.
func TestLiveBudgetOfFourAcceptsTheFifthContributor(t *testing.T) {
	t.Setenv("ANPFUEL_DATABASE_URL", "postgres://fixture:fixture@localhost/fixture")
	t.Setenv("ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS", "4")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	trusted, pool := freshStore(t)
	s := NewIntakeStore(pool, cfg.EvidenceMaxPendingPhotos)
	for i := 0; i < 5; i++ {
		storedPhoto(t, trusted, pool, fmt.Sprint("waiting-for-deletion-", i))
	}
	recordHealthySweep(t, s)
	sess := contributorSession(t, "next-contributor")
	if _, _, err := s.ReserveSession(context.Background(), sess, openBudget()); err != nil {
		t.Fatal("copies waiting for deletion refused the next photo:", err)
	}
	if _, _, err := s.ClaimUpload(context.Background(), sess.ID, "next-upload", time.Now()); err != nil {
		t.Fatal("copies waiting for deletion refused the next upload:", err)
	}
}

func TestReservationWithoutBytesHoldsNoSharedPlace(t *testing.T) {
	_, pool := freshStore(t)
	s := NewIntakeStore(pool, 4)
	recordHealthySweep(t, s)
	for i := 0; i < 12; i++ {
		if _, _, err := s.ReserveSession(context.Background(), contributorSession(t, fmt.Sprint("idle-", i)), openBudget()); err != nil {
			t.Fatalf("reservation %d without bytes was refused by idle reservations: %v", i+1, err)
		}
	}
}

// Completion needs no received photo, so it must not turn an empty reservation
// into work: 26 contributors at their daily allowance would close intake for an
// hour without sending a byte.
func TestCompletionWithoutBytesHoldsNoWorkPlace(t *testing.T) {
	_, pool := freshStore(t)
	s := NewIntakeStore(pool, config.MinEvidencePendingPhotos)
	ctx := context.Background()
	recordHealthySweep(t, s)
	var queued [][]byte
	for i := 0; i < maxPhotosInProgress; i++ {
		sess := contributorSession(t, fmt.Sprint("empty-", i/application.MaxReservesPerDay))
		if _, _, err := s.ReserveSession(ctx, sess, openBudget()); err != nil {
			t.Fatalf("reservation %d: %v", i+1, err)
		}
		if err := s.CompleteSession(ctx, sess.ID, enqueueStub(&queued)); err != nil {
			t.Fatal(err)
		}
	}
	sess := contributorSession(t, "real-photo")
	if _, _, err := s.ReserveSession(ctx, sess, openBudget()); err != nil {
		t.Fatal("completions without a photo refused the next reservation:", err)
	}
	if _, _, err := s.ClaimUpload(ctx, sess.ID, "real-photo", time.Now()); err != nil {
		t.Fatal("completions without a photo refused the next upload:", err)
	}
}

func TestOneContributorCannotTakeEveryPlace(t *testing.T) {
	_, pool := freshStore(t)
	s := NewIntakeStore(pool, 40)
	ctx := context.Background()
	recordHealthySweep(t, s)
	accepted := 0
	for i := 0; i < 40; i++ {
		_, _, err := s.ReserveSession(ctx, contributorSession(t, "greedy"), openBudget())
		if errors.Is(err, domain.ErrQuotaDenied) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		accepted++
	}
	if accepted < 1 || accepted > 10 {
		t.Fatalf("one contributor holds %d of 40 places, want at most a quarter", accepted)
	}
	if _, _, err := s.ReserveSession(ctx, contributorSession(t, "someone-else"), openBudget()); err != nil {
		t.Fatal("one contributor closed intake for the others:", err)
	}
}

// Cleanup starts at 22 h and runs once a minute. A copy that is due but waits
// for the next pass is not a failure; one that several passes missed is.
func TestIntakeClosesOnlyAfterCleanupHadItsChance(t *testing.T) {
	for _, tc := range []struct {
		age  time.Duration
		open bool
	}{{22*time.Hour + time.Minute, true}, {22*time.Hour + 20*time.Minute, false}} {
		for _, namespace := range []string{"original", "final", "unconfirmed"} {
			t.Run(fmt.Sprint(namespace, "/", tc.age), func(t *testing.T) {
				trusted, pool := freshStore(t)
				s := NewIntakeStore(pool, 40)
				ctx := context.Background()
				obj := readyFixture(t, trusted, newUUIDv4must(t), newUUIDv4must(t))
				age := tc.age.Seconds()
				if namespace != "original" {
					if _, err := pool.Exec(ctx, `UPDATE evidence_sessions SET quarantine_deleted_at=now()`); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				switch namespace {
				case "original":
					_, err = pool.Exec(ctx, `UPDATE evidence_sessions SET created_at=now()-make_interval(secs=>$1)`, age)
				case "final":
					_, err = pool.Exec(ctx, `UPDATE evidence_objects SET received_at=now()-make_interval(secs=>$1)`, age)
				case "unconfirmed":
					if _, err = pool.Exec(ctx, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at)
 SELECT final_key,session_id,sanitized_sha256,'PENDING',now()+interval '24 hours'-make_interval(secs=>$1) FROM evidence_objects`, age); err == nil {
						err = trusted.MarkFinalDeleted(ctx, obj.ID)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				recordHealthySweep(t, s)
				err = s.CheckIntake(ctx)
				if tc.open && err != nil {
					t.Fatal("a copy waiting for the next pass closed intake for everybody:", err)
				}
				if !tc.open && !errors.Is(err, application.ErrEnforcementUnhealthy) {
					t.Fatal("cleanup is behind and intake stayed open:", err)
				}
			})
		}
	}
}

// A pass over many copies takes seconds. The previous healthy pass keeps
// intake open meanwhile, but only for three minutes and never after a failure.
func TestRunningPassKeepsTheLastHealthyAnswer(t *testing.T) {
	_, pool := freshStore(t)
	s := NewIntakeStore(pool, 40)
	ctx := context.Background()
	if _, err := s.BeginSweepObservation(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckIntake(ctx); !errors.Is(err, application.ErrEnforcementUnhealthy) {
		t.Fatal("the first pass ever opened intake before it ended:", err)
	}
	recordHealthySweep(t, s)
	running, err := s.BeginSweepObservation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckIntake(ctx); err != nil {
		t.Fatal("a running pass closed intake after a healthy one:", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE evidence_sweep_observation SET last_success_at=now()-interval '4 minutes'`); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckIntake(ctx); !errors.Is(err, application.ErrEnforcementUnhealthy) {
		t.Fatal("a stuck pass kept intake open:", err)
	}
	if err := s.FinishSweepObservation(ctx, running, false); err != nil {
		t.Fatal(err)
	}
	recordHealthySweep(t, s)
	failed, err := s.BeginSweepObservation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSweepObservation(ctx, failed, false); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckIntake(ctx); !errors.Is(err, application.ErrEnforcementUnhealthy) {
		t.Fatal("a failed pass left intake open:", err)
	}
	if _, err := s.BeginSweepObservation(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckIntake(ctx); !errors.Is(err, application.ErrEnforcementUnhealthy) {
		t.Fatal("the pass after a failure reopened intake before it ended:", err)
	}
}

// An upload may wait for the admission lock while a cleanup pass records its
// result. That result is newer than the waiting transaction, not invalid.
func TestPassRecordedWhileAnUploadWaitsKeepsIntakeOpen(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	s := NewIntakeStore(pool, 40)
	recordHealthySweep(t, s)
	pass, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pass.Rollback(ctx)
	if _, err := pass.Exec(ctx, `SELECT pg_advisory_xact_lock(73001)`); err != nil {
		t.Fatal(err)
	}
	answer := make(chan error, 1)
	go func() { answer <- s.CheckIntake(ctx) }()
	waiting := false
	for deadline := time.Now().Add(2 * time.Second); !waiting && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks l JOIN pg_database d ON d.oid=l.database
 WHERE d.datname=current_database() AND l.locktype='advisory' AND NOT l.granted)`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if !waiting {
		t.Fatal("the upload never waited for the pass")
	}
	// One reading for the three: a healthy pass ends at its last success, and two
	// readings of clock_timestamp() may differ. It is still after the upload began.
	if _, err := pass.Exec(ctx, `UPDATE evidence_sweep_observation SET epoch=epoch+1,healthy=true,
 started_at=statement_timestamp(),finished_at=statement_timestamp(),last_success_at=statement_timestamp()`); err != nil {
		t.Fatal(err)
	}
	if err := pass.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-answer; err != nil {
		t.Fatal("a healthy pass closed intake for the upload that waited for it:", err)
	}
}

// These counts run under the global admission lock for every photo. Their cost
// must follow the open sessions, not the history of all transfers.
func TestIntakeCountsNeverScanTheTransferHistory(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,policy_version,quarantine_deleted_at)
 SELECT md5('past-'||n)::uuid,'past-'||(n%500),'past-'||n,'image/jpeg',1,'','q/past-'||n,'READY',now()-interval '3 days',now()-interval '2 days','evidence-v1',now() FROM generate_series(1,100000) n;
 INSERT INTO evidence_upload_transfers(session_id,lease_nonce,received_at) SELECT id,'',created_at FROM evidence_sessions;
 INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,policy_version)
 SELECT md5('open-'||n)::uuid,'open-'||n,'open-'||n,'image/jpeg',1,'','q/open-'||n,'ISSUED',now(),now()+interval '10 hours','evidence-v1' FROM generate_series(1,200) n;
 ANALYZE evidence_sessions; ANALYZE evidence_upload_transfers;`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../db/queries/evidence/evidence.sql")
	if err != nil {
		t.Fatal(err)
	}
	for name, arg := range map[string]any{"CountPendingPhotoSessions": 2001, "CountPhotosInProgress": 257, "CountContributorPhotoPlaces": "open-1"} {
		query := strings.Split(strings.Split(string(raw), "-- name: "+name+" :one\n")[1], ";\n")[0]
		query = strings.NewReplacer("@scan_limit", "$1", "@contributor_ref", "$1").Replace(query)
		rows, err := pool.Query(ctx, "EXPLAIN "+query, arg)
		if err != nil {
			t.Fatal(name, err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(plan.String(), "Seq Scan on evidence_upload_transfers") || strings.Contains(plan.String(), "Seq Scan on evidence_sessions") {
			t.Errorf("%s scans the whole history:\n%s", name, plan.String())
		}
	}
}
