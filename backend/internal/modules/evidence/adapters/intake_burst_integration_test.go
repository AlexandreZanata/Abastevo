//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// memoryStorage keeps the private bytes of a burst, so the test can prove that
// every one of them is gone afterwards.
type memoryStorage struct{ objects sync.Map }

func (m *memoryStorage) put(_ context.Context, key, _ string, body []byte) error {
	m.objects.Store(key, bytes.Clone(body))
	return nil
}

func (m *memoryStorage) get(_ context.Context, key string, _ int64) ([]byte, error) {
	raw, ok := m.objects.Load(key)
	if !ok {
		return nil, errors.New("synthetic missing object")
	}
	return raw.([]byte), nil
}

func (m *memoryStorage) remove(_ context.Context, key string) error {
	m.objects.Delete(key)
	return nil
}
func (m *memoryStorage) DeleteQuarantine(ctx context.Context, key string) error {
	return m.remove(ctx, key)
}
func (m *memoryStorage) DeleteFinal(ctx context.Context, key string) error { return m.remove(ctx, key) }

func (m *memoryStorage) len() int {
	n := 0
	m.objects.Range(func(any, any) bool { n++; return true })
	return n
}

func distinctPhoto(t *testing.T, seed int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{uint8(x*seed + y), uint8(y*seed + x), uint8(seed), 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type burst struct {
	refused    atomic.Int64 // uploads told to come back
	inProgress atomic.Int64 // highest count of photos sent or being verified
}

// runBurst sends one photo per contributor at once, with one serial worker and
// repeated cleanup passes beside them, until every photo is READY.
func runBurst(t *testing.T, s, trusted *Store, pool *pgxpool.Pool, private *memoryStorage, contributors int) *burst {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result := &burst{}
	queue := jobs.NewQueue(pool)
	enqueue := func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
		_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
		return err
	}
	stop := make(chan struct{})
	var background sync.WaitGroup
	background.Add(3)
	go func() { // the worker's general slot runs one verification at a time
		defer background.Done()
		for {
			job, err := queue.Claim(ctx, "verify-evidence", "burst", time.Minute)
			if errors.Is(err, jobs.ErrNoJob) {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
				}
				continue
			}
			if err != nil {
				t.Error(err)
				return
			}
			var payload struct {
				UploadID string `json:"upload_id"`
			}
			if err := json.Unmarshal(job.Payload, &payload); err != nil {
				t.Error(err)
				return
			}
			sess, err := trusted.Session(ctx, payload.UploadID)
			if err != nil {
				t.Error(err)
				return
			}
			out, err := app.Verify(ctx, app.VerifyPorts{Download: private.get, Upload: private.put,
				BeforeUpload: func(ctx context.Context, key, hash string) (app.FinalWrite, error) {
					return trusted.BeginVerificationWrite(ctx, sess.ID, key, hash, newUUIDv4must(t))
				}}, sess)
			if err == nil {
				_, err = trusted.RecordVerifiedGuarded(ctx, sess.ID, finalObject(t, out), out.Write)
			}
			if err == nil {
				err = queue.Complete(ctx, job.ID, job.LeaseToken)
			}
			if err != nil {
				t.Error("verification failed during the burst:", err)
				return
			}
		}
	}()
	go func() { // cleanup passes run beside the burst
		defer background.Done()
		for {
			if err := cleanupPass(ctx, trusted, private); err != nil {
				t.Error("cleanup pass failed during the burst:", err)
				return
			}
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	go func() {
		defer background.Done()
		for {
			n, err := evidence.New(pool).CountPhotosInProgress(ctx, 1000)
			if err != nil {
				t.Error(err)
				return
			}
			result.inProgress.Store(max(n, result.inProgress.Load()))
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	var phones sync.WaitGroup
	for i := 0; i < contributors; i++ {
		photo := distinctPhoto(t, i+1)
		sess := testSession(newUUIDv4must(t), newUUIDv4must(t))
		sess.ContributorRef = fmt.Sprint("burst-", i)
		sess.DeclaredBytes, sess.ClaimedSHA256 = int64(len(photo)), sha256hex(photo)
		phones.Add(1)
		go func() {
			defer phones.Done()
			for {
				err := sendPhoto(ctx, s, private, sess, photo, enqueue)
				if errors.Is(err, app.ErrEnforcementUnhealthy) && ctx.Err() == nil {
					result.refused.Add(1)
					time.Sleep(20 * time.Millisecond)
					continue
				}
				if err != nil {
					t.Error(sess.ContributorRef, err)
				}
				return
			}
		}()
	}
	phones.Wait()
	for ctx.Err() == nil {
		var ready int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM evidence_sessions WHERE status='READY'`).Scan(&ready); err != nil {
			t.Fatal(err)
		}
		if ready == contributors || t.Failed() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(stop)
	background.Wait()
	if ctx.Err() != nil {
		t.Fatal("the burst did not finish")
	}
	return result
}

func sendPhoto(ctx context.Context, s *Store, private *memoryStorage, sess domain.Session, photo []byte, enqueue func(context.Context, pgx.Tx, string, []byte, string) error) error {
	if err := s.CheckIntake(ctx); err != nil {
		return err
	}
	budget := domain.ReserveBudget{Now: time.Now(), DayStart: time.Now().Add(-24 * time.Hour), MaxCount: app.MaxReservesPerDay, MaxBytes: app.MaxReserveBytesPerDay}
	if _, _, err := s.ReserveSession(ctx, sess, budget); err != nil {
		return err
	}
	if _, _, err := s.ClaimUpload(ctx, sess.ID, sess.ID, time.Now()); err != nil {
		return err
	}
	if err := private.put(ctx, sess.QuarantineKey, sess.MIME, photo); err != nil {
		return err
	}
	if err := s.FinishUpload(ctx, sess.ID, sess.ID, true, int64(len(photo))); err != nil {
		return err
	}
	return s.CompleteSession(ctx, sess.ID, enqueue)
}

func cleanupPass(ctx context.Context, trusted *Store, private *memoryStorage) error {
	epoch, err := trusted.BeginSweepObservation(ctx)
	if err != nil {
		return err
	}
	rep, err := app.Sweep(ctx, app.SweepDeps{Batch: app.DefaultSweepBatch, Store: trusted, Storage: private})
	if err != nil {
		return err
	}
	return trusted.FinishSweepObservation(ctx, epoch, !rep.Overdue.Unhealthy())
}

func TestTwoHundredContributorsInOneMinute(t *testing.T) {
	const contributors = 200
	trusted, pool := freshStore(t)
	s := NewIntakeStore(pool, config.MinEvidencePendingPhotos)
	private := &memoryStorage{}
	recordHealthySweep(t, s)
	started := time.Now()
	result := runBurst(t, s, trusted, pool, private, contributors)
	t.Logf("%d photos sent and verified in %s, %d in progress at most", contributors, time.Since(started).Round(time.Millisecond), result.inProgress.Load())
	if result.refused.Load() != 0 {
		t.Fatalf("%d uploads were refused", result.refused.Load())
	}
	if peak := result.inProgress.Load(); peak > maxPhotosInProgress {
		t.Fatalf("%d photos in progress, limit %d", peak, maxPhotosInProgress)
	}

	// The same minute comes due 22 h later. One pass runs each minute: intake
	// stays open meanwhile and every copy is gone long before 24 h.
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE evidence_sessions SET created_at=created_at-interval '22 hours 1 minute';
 UPDATE evidence_objects SET created_at=created_at-interval '22 hours 1 minute',received_at=received_at-interval '22 hours 1 minute';
 UPDATE evidence_final_outputs SET created_at=created_at-interval '22 hours 1 minute',deadline_at=deadline_at-interval '22 hours 1 minute'`); err != nil {
		t.Fatal(err)
	}
	passes := 0
	for private.len() > 0 {
		if passes++; time.Duration(passes)*time.Minute > app.IntakeGrace {
			t.Fatalf("%d copies left after %d passes", private.len(), passes-1)
		}
		if err := s.CheckIntake(ctx); err != nil {
			t.Fatalf("intake closed while pass %d deletes copies on time: %v", passes, err)
		}
		if err := cleanupPass(ctx, trusted, private); err != nil {
			t.Fatal(err)
		}
	}
	if stored, err := evidence.New(pool).CountPendingPhotoSessions(ctx, 1000); err != nil || stored != 0 {
		t.Fatal("deleted copies still hold places", stored, err)
	}
	t.Logf("every copy deleted in %d one-minute passes", passes)
}

func TestBurstBeyondTheWorkLimitWaitsAndIsStillAccepted(t *testing.T) {
	trusted, pool := freshStore(t)
	s := NewIntakeStore(pool, config.MinEvidencePendingPhotos)
	s.maxInProgress = 8
	recordHealthySweep(t, s)
	result := runBurst(t, s, trusted, pool, &memoryStorage{}, 60)
	if peak := result.inProgress.Load(); peak > 8 {
		t.Fatalf("%d photos in progress, limit 8", peak)
	}
	if result.refused.Load() == 0 {
		t.Fatal("the work limit never applied")
	}
}

// Abandoned reservations carry no bytes. They must not queue behind real
// copies for storage deletion, or enough of them would close intake 22 h later.
func TestUnusedReservationsCloseWithoutStorageCalls(t *testing.T) {
	trusted, pool := freshStore(t)
	s := NewIntakeStore(pool, config.MinEvidencePendingPhotos)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,policy_version)
 SELECT md5('idle-'||n)::uuid,'idle-'||n,'idle','image/jpeg',1,'','q/idle-'||n,'ISSUED',now()-interval '22 hours 20 minutes',now()+interval '1 hour','evidence-v1' FROM generate_series(1,900) n`); err != nil {
		t.Fatal(err)
	}
	used := testSessionAt(newUUIDv4must(t), newUUIDv4must(t), time.Now().Add(-21*time.Hour))
	if _, _, err := trusted.ReserveSession(ctx, used, openBudget()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trusted.ClaimUpload(ctx, used.ID, "abandoned", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := trusted.FinishUpload(ctx, used.ID, "abandoned", false, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE evidence_sessions SET created_at=now()-interval '22 hours 20 minutes' WHERE id=$1`, used.ID); err != nil {
		t.Fatal(err)
	}
	private := &countingStorage{}
	epoch, err := trusted.BeginSweepObservation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := app.Sweep(ctx, app.SweepDeps{Batch: app.DefaultSweepBatch, Store: trusted, Storage: private})
	if err != nil {
		t.Fatal(err)
	}
	if err := trusted.FinishSweepObservation(ctx, epoch, true); err != nil {
		t.Fatal(err)
	}
	if rep.ExpiredSessions != 901 || private.deleted != 1 {
		t.Fatalf("closed %d sessions with %d storage deletions, want 901 with the one that had a transfer", rep.ExpiredSessions, private.deleted)
	}
	if err := s.CheckIntake(ctx); err != nil {
		t.Fatal("abandoned reservations closed intake:", err)
	}
}

type countingStorage struct{ deleted int }

func (c *countingStorage) DeleteQuarantine(context.Context, string) error { c.deleted++; return nil }
func (c *countingStorage) DeleteFinal(context.Context, string) error      { c.deleted++; return nil }

// A transfer admitted while the release statement runs keeps its original in
// the ordinary cleanup: the confirmation reads a fresh snapshot.
func TestUnusedReleaseNeverForgetsALateTransfer(t *testing.T) {
	trusted, pool := freshStore(t)
	ctx := context.Background()
	sess := testSession(newUUIDv4must(t), newUUIDv4must(t))
	if _, _, err := trusted.ReserveSession(ctx, sess, openBudget()); err != nil {
		t.Fatal(err)
	}
	upload, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer upload.Rollback(ctx)
	uid, err := mustUUID(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	q := evidence.New(upload)
	if _, err := q.GetUploadSessionForUpdate(ctx, uid); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	go func() {
		n, err := trusted.ReleaseUnusedReservations(ctx, sess.ExpiresAt.Add(time.Second), 10)
		if err == nil && n != 0 {
			err = fmt.Errorf("released %d reservations with a transfer", n)
		}
		released <- err
	}()
	time.Sleep(200 * time.Millisecond) // the release now waits for the row lock
	now := time.Now()
	if n, err := q.ClaimUploadTransfer(ctx, evidence.ClaimUploadTransferParams{SessionID: uid, LeaseNonce: "late", LeaseUntil: pgTime(now.Add(-time.Second)), At: pgTime(now)}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := upload.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	cands, err := trusted.QuarantineCandidates(ctx, now, 10)
	if err != nil || len(cands) != 1 || cands[0].ID != sess.ID {
		t.Fatal("the late transfer left cleanup", cands, err)
	}
}
