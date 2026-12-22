//go:build integration

package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	parent "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func outageDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	adminDSN := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if adminDSN == "" {
		t.Fatal("ANPFUEL_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("evidence_outage_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := pgx.Connect(ctx, adminDSN)
		if err != nil {
			t.Error(err)
			return
		}
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if _, err := migratetest.Apply(ctx, u.String(), dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// A photo is complete when storage goes away. The test walks the time that the
// queue really schedules, one cleanup pass per minute, until storage returns.
func TestPhotoSurvivesAStorageOutage(t *testing.T) {
	photo, err := os.ReadFile(filepath.Join("..", "media", "testdata", "valid-4x4.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(photo)
	for name, tc := range map[string]struct{ reads, writes bool }{
		"nothing answers":       {reads: false, writes: false},
		"reads work, writes no": {reads: true, writes: false},
	} {
		t.Run(name, func(t *testing.T) {
			const outage = 15 * time.Minute
			ctx := context.Background()
			pool := outageDatabase(t)
			store, queue := parent.NewStore(pool), jobs.NewQueue(pool)
			id, err := jobs.NewUUIDv4()
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if _, _, err := store.ReserveSession(ctx, domain.Session{ID: id, ContributorRef: "outage", ClientSessionID: "outage", MIME: domain.AllowedMIME,
				DeclaredBytes: int64(len(photo)), MaxBytes: domain.MaxUploadBytes, ClaimedSHA256: hex.EncodeToString(sum[:]), QuarantineKey: "q/outage",
				Status: domain.StateIssued, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(domain.SessionTTL), PolicyVersion: "evidence-v1"},
				domain.ReserveBudget{Now: now, DayStart: now.Add(-24 * time.Hour), MaxCount: 10, MaxBytes: 10 * domain.MaxUploadBytes}); err != nil {
				t.Fatal(err)
			}
			if err := store.CompleteSession(ctx, id, func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
				_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{}) // as cmd/api enqueues it
				return err
			}); err != nil {
				t.Fatal(err)
			}
			var elapsed time.Duration
			var stored sync.Map
			down := errors.New("synthetic storage outage")
			remove := func(_ context.Context, key string) error {
				if elapsed < outage {
					return down
				}
				stored.Delete(key)
				return nil
			}
			dispatcher := &jobs.Dispatcher{Queue: queue, WorkerID: "outage", LeaseTTL: 5 * time.Minute, RetryDelay: time.Minute, Handlers: map[string]jobs.Handler{
				"verify-evidence": Verify{Store: store, NewID: jobs.NewUUIDv4, Verify: func(ctx context.Context, sess domain.Session) (evidenceapp.Outcome, error) {
					return evidenceapp.Verify(ctx, evidenceapp.VerifyPorts{
						BeforeUpload: func(ctx context.Context, key, hash string) (evidenceapp.FinalWrite, error) {
							nonce, err := jobs.NewUUIDv4()
							if err != nil {
								return evidenceapp.FinalWrite{}, err
							}
							return store.BeginVerificationWrite(ctx, sess.ID, key, hash, nonce)
						},
						Download: func(context.Context, string, int64) ([]byte, error) {
							if elapsed < outage && !tc.reads {
								return nil, down
							}
							return photo, nil
						},
						Upload: func(_ context.Context, key, _ string, body []byte) error {
							if elapsed < outage && !tc.writes {
								return down
							}
							stored.Store(key, body)
							return nil
						},
					}, sess)
				}},
			}}
			for attempts := 1; ; attempts++ {
				if found, err := dispatcher.RunOnce(ctx); err != nil || !found {
					t.Fatalf("no attempt after %s: %v", elapsed, err)
				}
				sess, err := store.Session(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if sess.Status == domain.StateReady {
					if _, ok := stored.Load("f/" + sess.ClaimedSHA256); !ok {
						t.Fatal("READY without a stored copy")
					}
					t.Logf("verified after %s with %d attempts", elapsed, attempts)
					return
				}
				var status string
				var wait float64
				if err := pool.QueryRow(ctx, `SELECT status, extract(epoch FROM not_before-now()) FROM job_queue WHERE kind='verify-evidence'`).Scan(&status, &wait); err != nil {
					t.Fatal(err)
				}
				if status == "dead" {
					t.Fatalf("the photo was given up after %s, %d attempts", elapsed, attempts)
				}
				for end := elapsed + time.Duration(wait*float64(time.Second)).Round(time.Minute); elapsed < end; {
					elapsed += time.Minute
					if _, err := pool.Exec(ctx, `UPDATE evidence_final_outputs SET lease_until=lease_until-interval '1 minute'`); err != nil {
						t.Fatal(err)
					}
					_, _ = store.ReconcileFinalOutputs(ctx, time.Now(), 32, remove)
				}
				if _, err := pool.Exec(ctx, `UPDATE job_queue SET not_before=now() WHERE kind='verify-evidence'`); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
