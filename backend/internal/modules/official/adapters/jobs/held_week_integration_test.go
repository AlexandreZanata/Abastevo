//go:build integration

package jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// heldImport is one import job, as discovery queues it, in the real queue.
type heldImport struct {
	pool     *pgxpool.Pool
	worker   jobs.Dispatcher
	payload  ImportPayload
	requests atomic.Int64
	body     atomic.Pointer[[]byte]
}

func checksumOf(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func newHeldImport(t *testing.T, pool *pgxpool.Pool, start time.Time, body []byte) *heldImport {
	t.Helper()
	h := &heldImport{pool: pool}
	h.body.Store(&body)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.requests.Add(1)
		_, _ = w.Write(*h.body.Load())
	}))
	t.Cleanup(srv.Close)
	first, last := weekStrings(start)
	h.payload = ImportPayload{
		Version: 1, SourceURL: srv.URL + "/arquivos-lpc/2025/held.xlsx",
		SurveyStart: first, SurveyEnd: last, Checksum: checksumOf(body),
	}
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	weekly.Known = parentdirectory.NewRepository(pool).KnownCNPJs
	h.worker = jobs.Dispatcher{
		Queue: jobs.NewQueue(pool), Handlers: map[string]jobs.Handler{"anp-import": weekly},
		WorkerID: "held-week", RetryDelay: time.Millisecond,
	}
	return h
}

// attempts queues the job and runs it until its last attempt.
func (h *heldImport) attempts(t *testing.T, key string, attempts int32) (status, lastError string) {
	t.Helper()
	raw, err := json.Marshal(h.payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Enqueue(t.Context(), platform.DBTX(h.pool), "anp-import", raw, key, attempts, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for range attempts {
		if _, err := h.worker.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond) // The next attempt waits a millisecond.
	}
	if err := h.pool.QueryRow(t.Context(), "SELECT status, coalesce(last_error, '') FROM job_queue WHERE dedupe_key = $1", key).Scan(&status, &lastError); err != nil {
		t.Fatal(err)
	}
	return status, lastError
}

// A held week was one more completed job: nobody knew that prices had stopped.
func TestAHeldWeekEndsAsADeadJobWithItsReason(t *testing.T) {
	five := cuiabaWeek(pastWeek)[:5]
	broken := cuiabaWeek(pastWeek)[:5]
	broken[4].price = "-"
	for code, body := range map[string][]byte{
		odomain.HoldRowDrop:         weekWorkbook(t, pastWeek, five[:2]),
		odomain.HoldQuarantineShare: weekWorkbook(t, pastWeek, broken),
		odomain.HoldEmpty:           weekWorkbook(t, pastWeek, nil),
	} {
		t.Run(code, func(t *testing.T) {
			pool := freshPool(t)
			if err := weeklyImport(t, pool, pastWeek, five, nil); err != nil {
				t.Fatal(err)
			}
			published := text(t, pool, "SELECT revision_id::text FROM official_current_revisions")

			h := newHeldImport(t, pool, pastWeek, body)
			status, lastError := h.attempts(t, "held", 3)
			if status != "dead" {
				t.Errorf("job = %s, want dead", status)
			}
			if want := "import: the week of 2025-11-16 was refused: " + odomain.ExplainHold(code); lastError != want {
				t.Errorf("last error = %q, want %q", lastError, want)
			}
			if got := h.requests.Load(); got != 1 {
				t.Errorf("%d requests to the source, want only the first download", got)
			}
			if got := text(t, pool, "SELECT revision_id::text FROM official_current_revisions"); got != published {
				t.Errorf("published revision = %s, want %s", got, published)
			}
			if n := count(t, pool, "SELECT count(*) FROM official_station_prices WHERE revision_id = $1", published); n != 5 {
				t.Errorf("the published week has %d prices, want 5", n)
			}
		})
	}
}

// A job of the previous release does not say its checksum. It downloads again
// and tells the same reason.
func TestAHeldWeekOfAnOlderJobTellsItsReason(t *testing.T) {
	pool := freshPool(t)
	if err := weeklyImport(t, pool, pastWeek, cuiabaWeek(pastWeek), nil); err != nil {
		t.Fatal(err)
	}
	h := newHeldImport(t, pool, pastWeek, weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)[:2]))
	h.payload.Checksum = ""
	status, lastError := h.attempts(t, "older", 2)
	if status != "dead" || !strings.Contains(lastError, odomain.ExplainHold(odomain.HoldRowDrop)) {
		t.Errorf("job = %s %q", status, lastError)
	}
	if got := h.requests.Load(); got != 2 {
		t.Errorf("%d requests, want one for each attempt", got)
	}
	// Runs of the first releases did not keep the reason either.
	if _, err := pool.Exec(t.Context(), "UPDATE official_import_runs SET error_summary = '{}' WHERE status = 'failed'"); err != nil {
		t.Fatal(err)
	}
	status, lastError = h.attempts(t, "without a reason", 1)
	if status != "dead" || !strings.HasSuffix(lastError, "was refused: the reason was not recorded") {
		t.Errorf("job = %s %q", status, lastError)
	}
}

// The refusal belongs to the content: when ANP replaces the file, the job of the
// new content enters.
func TestACorrectedFileOfAHeldWeekIsPublished(t *testing.T) {
	pool := freshPool(t)
	if err := weeklyImport(t, pool, pastWeek.AddDate(0, 0, -7), cuiabaWeek(pastWeek.AddDate(0, 0, -7)), nil); err != nil {
		t.Fatal(err)
	}
	h := newHeldImport(t, pool, pastWeek, weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)[:2]))
	if status, _ := h.attempts(t, "first", 1); status != "dead" {
		t.Fatalf("job of the broken file = %s, want dead", status)
	}
	whole := weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek))
	h.body.Store(&whole)
	h.payload.Checksum = checksumOf(whole)
	if status, lastError := h.attempts(t, "second", 1); status != "done" && status != "completed" {
		t.Errorf("job of the corrected file = %s %q", status, lastError)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions WHERE survey_start = '2025-11-16'"); n != 1 {
		t.Error("the corrected week was not published")
	}
}
