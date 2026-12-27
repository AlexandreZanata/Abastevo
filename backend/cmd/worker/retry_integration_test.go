//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	evidencejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/jobs"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	evidencedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	officialdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// verifyingPhoto stores a completed upload and its queued job, like the API.
func verifyingPhoto(t *testing.T, pool *pgxpool.Pool, store *evidenceadapters.Store) (evidencedomain.Session, []byte) {
	t.Helper()
	photo, err := os.ReadFile(filepath.Join("..", "..", "internal", "modules", "evidence", "adapters", "media", "testdata", "valid-4x4.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := jobs.NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(photo)
	session, _, err := evidencedomain.NewSession(evidencedomain.Params{
		ID: id, ContributorRef: "tok-retry", ClientSessionID: "upl-retry", MIME: "image/jpeg", DeclaredBytes: 512 << 10,
		ClaimedSHA256: hex.EncodeToString(sum[:]), QuarantineKey: "q/" + strings.ReplaceAll(id, "-", ""), CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ReserveSession(t.Context(), session, evidencedomain.ReserveBudget{
		Now: time.Now(), DayStart: time.Unix(0, 0), MaxCount: 1 << 30, MaxBytes: 1 << 62,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteSession(t.Context(), id, func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
		_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return session, photo
}

// Four minutes without storage lost the photo of a driver for good. The two
// cases differ: a failed upload also has to wait until the sweep proved that
// no copy was left behind.
func TestPhotoSurvivesAStorageOutage(t *testing.T) {
	const outage = 15 * time.Minute
	for _, failing := range []string{"download", "upload"} {
		t.Run(failing, func(t *testing.T) {
			pool := freshNativeWorkerDB(t)
			store := evidenceadapters.NewStore(pool)
			session, photo := verifyingPhoto(t, pool, store)
			var elapsed time.Duration
			reach := func(operation string) error {
				if elapsed < outage && (operation == failing || operation == "delete") {
					return errors.New("storage is away")
				}
				return nil
			}
			handler := evidencejobs.Verify{
				Store: store, NewID: jobs.NewUUIDv4,
				Verify: func(ctx context.Context, session evidencedomain.Session) (evidenceapp.Outcome, error) {
					return evidenceapp.Verify(ctx, evidenceapp.VerifyPorts{
						Clock: time.Now,
						BeforeUpload: func(ctx context.Context, key, hash string) (evidenceapp.FinalWrite, error) {
							nonce, err := jobs.NewUUIDv4()
							if err != nil {
								return evidenceapp.FinalWrite{}, err
							}
							return store.BeginVerificationWrite(ctx, session.ID, key, hash, nonce)
						},
						Download: func(context.Context, string, int64) ([]byte, error) { return photo, reach("download") },
						Upload:   func(context.Context, string, string, []byte) error { return reach("upload") },
					}, session)
				},
			}
			dispatcher := &jobs.Dispatcher{
				Queue: jobs.NewQueue(pool), Handlers: map[string]jobs.Handler{handler.Kind(): handler},
				WorkerID: "retry-test", RetryDelay: time.Minute,
			}
			attempts := 0
			for ; elapsed < 22*time.Hour; elapsed += time.Minute {
				worked, err := dispatcher.RunOnce(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if worked {
					attempts++
				}
				got, err := store.Session(t.Context(), session.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Status == evidencedomain.StateReady {
					t.Logf("%s outage: READY after %s, attempt %d", failing, elapsed, attempts)
					return
				}
				var status string
				if err := pool.QueryRow(t.Context(), "SELECT status FROM job_queue WHERE kind = 'verify-evidence'").Scan(&status); err != nil {
					t.Fatal(err)
				}
				if status == "dead" {
					t.Fatalf("the photo is lost %s into an outage of %s, after %d attempts", elapsed, outage, attempts)
				}
				// The sweep runs every minute. Then a minute passes.
				_, _ = store.ReconcileFinalOutputs(t.Context(), time.Now(), evidenceapp.FinalCleanupBatch, func(context.Context, string) error { return reach("delete") })
				for _, passed := range []string{
					"UPDATE job_queue SET not_before = not_before - interval '1 minute' WHERE status = 'queued'",
					"UPDATE evidence_final_outputs SET lease_until = lease_until - interval '1 minute' WHERE lease_until IS NOT NULL",
				} {
					if _, err := pool.Exec(t.Context(), passed); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Fatal("the photo never became READY")
		})
	}
}

// A dead import kept its key, so every later discovery of the same file
// converged on it and the week was never imported.
func TestDeadImportGetsAnotherLife(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	enqueue := enqueueOfficialImport(pool)
	payload := officialjobs.ImportPayload{Version: 1, SourceURL: "https://source.example/week.xlsx", SurveyStart: "2026-12-13", SurveyEnd: "2026-12-19"}
	discover := func() (live, all int) {
		t.Helper()
		if ended, err := enqueue(t.Context(), payload, "anp-import:week:sha"); err != nil || ended {
			t.Fatalf("ended = %t, %v", ended, err)
		}
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FILTER (WHERE status = 'queued'), count(*) FROM job_queue WHERE kind = 'anp-import'").Scan(&live, &all); err != nil {
			t.Fatal(err)
		}
		return live, all
	}
	end := func(status string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), "UPDATE job_queue SET status = $1 WHERE kind = 'anp-import' AND status = 'queued'", status); err != nil {
			t.Fatal(err)
		}
	}
	if live, all := discover(); live != 1 || all != 1 {
		t.Fatalf("first discovery = %d live of %d", live, all)
	}
	var attempts int32
	if err := pool.QueryRow(t.Context(), "SELECT max_attempts FROM job_queue WHERE kind = 'anp-import'").Scan(&attempts); err != nil || attempts != officialImportAttempts {
		t.Fatalf("attempts = %d %v, want %d", attempts, err, officialImportAttempts)
	}
	for life := 1; life <= officialImportLives; life++ {
		if live, all := discover(); live != 1 || all != life {
			t.Fatalf("discovery while life %d is queued = %d live of %d", life, live, all)
		}
		end("dead")
		want := min(life+1, officialImportLives)
		wantLive := want - life
		if live, all := discover(); live != wantLive || all != want {
			t.Fatalf("discovery after life %d ended = %d live of %d, want %d of %d", life, live, all, wantLive, want)
		}
	}
}

// The lives of a refused file end within days, long before a release brings the
// name that ANP changed. The new reader then has to see the file by itself, once
// (B-BR-SOURCE-11).
func TestARefusedImportIsQueuedForANewReader(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	enqueue := enqueueOfficialImport(pool)
	importer := officialadapters.NewImporter(pool)
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	for status, before := range map[string]int{"dead": officialImportLives, "done": 1} { // The first releases ended it as done.
		t.Run(status, func(t *testing.T) {
			payload := officialjobs.ImportPayload{
				Version: 1, SourceURL: "https://source.example/" + status + ".xlsx", Checksum: "sha256:" + status,
				SurveyStart: "2026-12-13", SurveyEnd: "2026-12-19",
			}
			refusedBy := func(reader string) {
				t.Helper()
				begun, err := importer.BeginRun(t.Context(), officialdomain.ImportKey{
					SourceURL: payload.SourceURL, SourceChecksum: payload.Checksum, ParserVersion: reader,
				}, start, start.AddDate(0, 0, 6))
				if err != nil {
					t.Fatal(err)
				}
				tally := officialdomain.QuarantineTally{Found: []officialdomain.Finding{{Code: officialdomain.HoldMissingColumn}}}
				if end, err := importer.FinishRun(t.Context(), begun.RunID, begun.RevisionID, &tally); err != nil || end.Published {
					t.Fatalf("finish = %+v, %v", end, err)
				}
			}
			discover := func(want int) {
				t.Helper()
				if _, err := enqueue(t.Context(), payload, "anp-import:"+payload.Checksum); err != nil {
					t.Fatal(err)
				}
				if _, err := pool.Exec(t.Context(), "UPDATE job_queue SET status = $1 WHERE status = 'queued'", status); err != nil {
					t.Fatal(err)
				}
				var all int
				if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM job_queue WHERE payload->>'checksum' = $1", payload.Checksum).Scan(&all); err != nil || all != want {
					t.Errorf("%d jobs, %v; want %d", all, err, want)
				}
			}
			refusedBy("anp-v2")
			for life := range before {
				discover(life + 1)
			}
			discover(before + 1)
			refusedBy(officialjobs.ParserVersion)
			for range 3 {
				discover(before + 1)
			}
		})
	}
}

func TestFinishedImportStaysFinished(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	enqueue := enqueueOfficialImport(pool)
	payload := officialjobs.ImportPayload{Version: 1, SourceURL: "https://source.example/week.xlsx"}
	for run := range 3 {
		// Discovery tells the week that still has no prices then.
		if ended, err := enqueue(t.Context(), payload, "anp-import:week:sha"); err != nil || ended != (run > 0) {
			t.Fatalf("discovery %d: ended = %t, %v", run, ended, err)
		}
		if _, err := pool.Exec(t.Context(), "UPDATE job_queue SET status = 'done'"); err != nil {
			t.Fatal(err)
		}
	}
	var all int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM job_queue").Scan(&all); err != nil || all != 1 {
		t.Fatalf("a finished import was queued again: %d rows %v", all, err)
	}
}
