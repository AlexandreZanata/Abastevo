//go:build integration

package jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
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
	for code, tc := range map[string]struct {
		body   []byte
		detail string
	}{
		odomain.HoldRowDrop:         {weekWorkbook(t, pastWeek, five[:2]), " (2 rows, 5 before)"},
		odomain.HoldQuarantineShare: {weekWorkbook(t, pastWeek, broken), " (1 of 5 rows, most of them invalid-price (1))"},
		odomain.HoldEmpty:           {weekWorkbook(t, pastWeek, nil), ""},
	} {
		t.Run(code, func(t *testing.T) {
			pool := freshPool(t)
			if err := weeklyImport(t, pool, pastWeek, five, nil); err != nil {
				t.Fatal(err)
			}
			published := text(t, pool, "SELECT revision_id::text FROM official_current_revisions")

			h := newHeldImport(t, pool, pastWeek, tc.body)
			status, lastError := h.attempts(t, "held", 3)
			if status != "dead" {
				t.Errorf("job = %s, want dead", status)
			}
			if want := "import: the week of 2025-11-16 was refused: " + odomain.ExplainHold(code) + tc.detail; lastError != want {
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

// Each shared file that is held (contracts/testdata/anp-source/cases) arrives at
// the address of a week that is already published.
func TestSharedCasesThatAreHeldKeepThePublishedWeek(t *testing.T) {
	const dir = "../../../../../../contracts/testdata/anp-source/cases/"
	var index struct {
		Files []struct{ File, Hold string } `json:"files"`
	}
	raw, err := os.ReadFile(dir + "cases-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	week := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	pool := freshPool(t)
	original, err := os.ReadFile(dir + "original.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if err := weeklyWorkbook(t, pool, week, original, nil); err != nil {
		t.Fatal(err)
	}
	const answers = `SELECT string_agg(p::text, ' ' ORDER BY p.source_row) || c.revision_id::text
		FROM official_current_revisions c JOIN official_station_prices p USING (revision_id) GROUP BY c.revision_id`
	published := text(t, pool, answers)
	public := stationAnswers(t, pool, "11222333000181")
	held := 0
	for _, file := range index.Files {
		if file.Hold == "" {
			continue
		}
		held++
		t.Run(file.File, func(t *testing.T) {
			body, err := os.ReadFile(dir + file.File)
			if err != nil {
				t.Fatal(err)
			}
			h := newHeldImport(t, pool, week, body)
			status, lastError := h.attempts(t, file.File, 2)
			if status != "dead" || !strings.HasPrefix(lastError, "import: the week of 2026-06-07 was refused: "+odomain.ExplainHold(file.Hold)) {
				t.Errorf("job = %s %q, want %s", status, lastError, file.Hold)
			}
			if got := h.requests.Load(); got != 1 {
				t.Errorf("%d requests, want one: the second attempt knows the reason", got)
			}
			for _, private := range []string{"4218406000104", "11222333000181", "12ABC34501DE35", "ALFA", "BETA", "GAMA"} {
				if strings.Contains(strings.ToUpper(lastError), private) {
					t.Errorf("the message shows a row: %q", lastError)
				}
			}
			if text(t, pool, answers) != published || stationAnswers(t, pool, "11222333000181") != public {
				t.Error("the published week or the public answers changed")
			}
		})
	}
	if held < 10 {
		t.Errorf("only %d files are held", held)
	}
}

// stationAnswers is what the public history of a station says.
func stationAnswers(t *testing.T, pool *pgxpool.Pool, cnpj string) string {
	t.Helper()
	station, err := parentdirectory.NewRepository(pool).ResolveCNPJ(t.Context(), cnpj, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	prices, err := officialread.NewReader(pool).Groups(t.Context(), station.ID, "")
	if err != nil || len(prices) == 0 {
		t.Fatalf("%d prices, %v", len(prices), err)
	}
	answer, err := json.Marshal(prices)
	if err != nil {
		t.Fatal(err)
	}
	return string(answer)
}

// A release with a new reader must not publish the weeks again: their stations,
// comparisons and notices would all start over (B-BR-SOURCE-11).
func TestANewReaderLeavesPublishedWeeksAlone(t *testing.T) {
	pool := freshPool(t)
	notices := officialadapters.WeekNoticeStore{Pool: pool}
	now := pastWeek.AddDate(0, 0, 9)
	claim := func(want odomain.NoticeAction) {
		t.Helper()
		now = now.Add(time.Hour)
		week, action, err := notices.Claim(t.Context(), now)
		if err != nil || action != want {
			t.Fatalf("notice = %v, %v; want %v", action, err, want)
		}
		if action == odomain.NoticeSend {
			if err := notices.MarkSent(t.Context(), week, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	before := pastWeek.AddDate(0, 0, -7)
	if err := weeklyImport(t, pool, before, cuiabaWeek(before), nil); err != nil {
		t.Fatal(err)
	}
	claim(odomain.NoticeBaseline)
	h := newHeldImport(t, pool, pastWeek, weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek)))
	if status, lastError := h.attempts(t, "first", 1); status != "done" {
		t.Fatalf("job = %s %q", status, lastError)
	}
	claim(odomain.NoticeSend)
	const current = "SELECT revision_id::text FROM official_current_revisions WHERE survey_start = '2025-11-16'"
	published := text(t, pool, current)
	if _, err := pool.Exec(t.Context(), "UPDATE official_import_runs SET parser_version = 'anp-v2'"); err != nil {
		t.Fatal(err)
	}
	if status, lastError := h.attempts(t, "after the release", 1); status != "done" {
		t.Fatalf("job = %s %q", status, lastError)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_revisions"); n != 2 || text(t, pool, current) != published {
		t.Errorf("%d revisions, or another one is current", n)
	}
	claim(odomain.NoticeNone)

	// A corrected file of the same week is a new revision, and still one notice.
	corrected := cuiabaWeek(pastWeek)
	corrected[0].price = "3,950"
	body := weekWorkbook(t, pastWeek, corrected)
	h.body.Store(&body)
	h.payload.Checksum = checksumOf(body)
	if status, lastError := h.attempts(t, "corrected", 1); status != "done" || text(t, pool, current) == published {
		t.Errorf("corrected file: job %s %q", status, lastError)
	}
	claim(odomain.NoticeNone)
}

// What an older reader refused is read once more by a new one. A release that only
// adds a name to the shared tables is a new reader too: the runbook sends a column
// that ANP renamed there, and the held file has to enter then.
func TestANewReaderReadsRefusedBytesAgain(t *testing.T) {
	for name, older := range map[string]string{"another code": "anp-v2", "other tables": "anp-v3", "other tables, accepted": "anp-v3-00000000:accepted-01020304"} {
		t.Run(name, func(t *testing.T) { readsAgainAfter(t, older) })
	}
}

func readsAgainAfter(t *testing.T, reader string) {
	pool := freshPool(t)
	whole := weekWorkbook(t, pastWeek, cuiabaWeek(pastWeek))
	h := newHeldImport(t, pool, pastWeek, whole)
	importer := officialadapters.NewImporter(pool)
	old, err := importer.BeginRun(t.Context(), odomain.ImportKey{
		SourceURL: h.payload.SourceURL, SourceChecksum: h.payload.Checksum, ParserVersion: reader,
	}, pastWeek, pastWeek.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	if fin, err := importer.FinishRun(t.Context(), old.RunID, old.RevisionID, &odomain.QuarantineTally{}); err != nil || fin.Published {
		t.Fatalf("old refusal = %+v, %v", fin, err)
	}
	if status, lastError := h.attempts(t, "after the release", 1); status != "done" {
		t.Fatalf("job = %s %q", status, lastError)
	}
	if n := count(t, pool, "SELECT count(*) FROM official_current_revisions"); n != 1 {
		t.Error("the week was not published")
	}
}
