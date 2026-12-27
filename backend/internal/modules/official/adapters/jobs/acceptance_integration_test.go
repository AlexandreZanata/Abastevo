//go:build integration

package jobs

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// surveySource answers with the file of each week and runs the import jobs.
type surveySource struct {
	t      *testing.T
	pool   *pgxpool.Pool
	url    string
	mu     sync.Mutex
	files  map[string][]byte
	worker jobs.Dispatcher
}

func newSurveySource(t *testing.T, pool *pgxpool.Pool) *surveySource {
	t.Helper()
	s := &surveySource{t: t, pool: pool, files: map[string][]byte{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _ = w.Write(s.files[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	weekly := importHandler(t, pool, loopbackEntries(t, srv.URL))
	weekly.Known = parentdirectory.NewRepository(pool).KnownCNPJs
	s.worker = jobs.Dispatcher{
		Queue: jobs.NewQueue(pool), Handlers: map[string]jobs.Handler{"anp-import": weekly},
		WorkerID: "survey", RetryDelay: time.Hour,
	}
	return s
}

// publish puts the file of a week at its address and queues the import with one try.
func (s *surveySource) publish(start time.Time, body []byte) (checksum string) {
	s.t.Helper()
	first, last := weekStrings(start)
	path := "/arquivos-lpc/2025/" + first + ".xlsx"
	s.mu.Lock()
	s.files[path] = body
	s.mu.Unlock()
	payload := `{"version":1,"source_url":"` + s.url + path + `","survey_start":"` + first + `","survey_end":"` + last + `","checksum":"` + checksumOf(body) + `"}`
	if _, err := jobs.Enqueue(s.t.Context(), platform.DBTX(s.pool), "anp-import", []byte(payload), checksumOf(body), 1, time.Time{}); err != nil {
		s.t.Fatal(err)
	}
	s.work()
	return checksumOf(body)
}

// work runs the jobs that can run now.
func (s *surveySource) work() {
	s.t.Helper()
	for range 10 {
		worked, err := s.worker.RunOnce(s.t.Context())
		if err != nil {
			s.t.Fatal(err)
		}
		if !worked {
			return
		}
	}
	s.t.Fatal("the queue never ends")
}

func (s *surveySource) publishedWeeks() string {
	return text(s.t, s.pool, "SELECT coalesce(string_agg(survey_start::text, ' ' ORDER BY survey_start), '') FROM official_current_revisions")
}

func (s *surveySource) accept(checksum string, reasons ...string) (officialadapters.Accepted, error) {
	_, accepted, err := officialadapters.NewImporter(s.pool).Accept(context.Background(), officialadapters.Acceptance{
		Checksum: checksum, Reasons: reasons, Note: "the tax changed", OperatorID: "op-7",
	}, pastWeek.AddDate(0, 0, -70), queueAccepted)
	return accepted, err
}

func queueAccepted(ctx context.Context, tx pgx.Tx, week officialadapters.HeldWeek, accepted officialadapters.Accepted) error {
	_, err := QueueHeldWeek(ctx, tx, week, "accepted-"+accepted.ID)
	return err
}

func nationalPrices(t *testing.T, start time.Time, ethanol float64) []byte {
	t.Helper()
	rows := nationalWeek(t)
	changePrices(rows, "ETANOL", ethanol)
	return nationalWorkbook(t, start, rows)
}

// After a real price shock each week is held against the last published one. The
// first acceptance is enough: the next week is compared with the accepted one.
func TestAcceptingAWeekLetsTheNextOneIn(t *testing.T) {
	pool := freshPool(t)
	s := newSurveySource(t, pool)
	first, second, third := pastWeek.AddDate(0, 0, -7), pastWeek, pastWeek.AddDate(0, 0, 7)
	s.publish(first, nationalPrices(t, first, 1))
	shock := s.publish(second, nationalPrices(t, second, 1.30))
	s.publish(third, nationalPrices(t, third, 1.31))
	if got := s.publishedWeeks(); got != "2025-11-09" {
		t.Fatalf("published weeks = %s, want only the one before the shock", got)
	}
	held, err := officialadapters.NewImporter(pool).HeldWeeks(t.Context(), first)
	if err != nil || len(held) != 2 || !held[0].Acceptable() || held[0].Checksum != shock || held[0].HasPrices || held[0].Accepted != nil ||
		len(held[0].Findings) != 1 || held[0].Findings[0] != (odomain.Finding{Code: odomain.HoldPriceJump, Detail: "ETHANOL: +30%"}) || held[0].Staged != 600 {
		t.Fatalf("held weeks = %+v, %v", held, err)
	}
	accepted, err := s.accept(shock, odomain.HoldPriceJump)
	if err != nil || accepted.Already {
		t.Fatalf("accept = %+v, %v", accepted, err)
	}
	if held, err := officialadapters.NewImporter(pool).HeldWeeks(t.Context(), first); err != nil || len(held) != 2 || held[0].Accepted == nil || held[0].Accepted.OperatorID != "op-7" || held[1].Accepted != nil {
		t.Errorf("before the import, held weeks = %+v, %v", held, err)
	}
	s.work()
	if got := s.publishedWeeks(); got != "2025-11-09 2025-11-16 2025-11-23" {
		t.Errorf("published weeks = %s, want all three", got)
	}
	if held, err := officialadapters.NewImporter(pool).HeldWeeks(t.Context(), first); err != nil || len(held) != 0 {
		t.Errorf("held weeks = %+v, %v", held, err)
	}
	if by := text(t, pool, `SELECT run.error_summary->>'accepted' FROM official_import_runs run JOIN official_revisions r ON r.import_run_id = run.id
		WHERE r.survey_start = '2025-11-16' AND run.status = 'completed'`); by != accepted.ID {
		t.Errorf("the published run names the acceptance %q, want %q", by, accepted.ID)
	}
	if n := count(t, pool, "SELECT count(*) FROM source_acceptances"); n != 1 {
		t.Errorf("%d acceptances, want one", n)
	}
}

// The price history brings a past week without creating stations (B-BR-HIST-03),
// and so does the acceptance of one that it held.
func TestAnAcceptedPastWeekCreatesNoStation(t *testing.T) {
	pool := freshPool(t)
	for seller := range 120 { // Half of the sellers of the sheet.
		knownStation(t, pool, seller+1)
	}
	s := newSurveySource(t, pool)
	history := historyImport(pool)
	history.Fetch = s.worker.Handlers[importKind].(Import).Fetch
	s.worker.Handlers[HistoryImportKind] = history
	before := pastWeek.AddDate(0, 0, -7)
	usual, shock := nationalPrices(t, before, 1), nationalPrices(t, pastWeek, 1.30)
	if err := history.ImportWeek(t.Context(), "https://example.test/before.xlsx", checksumOf(usual), bytes.NewReader(usual)); err != nil {
		t.Fatal(err)
	}
	const path = "/arquivos-lpc/2025/shock.xlsx"
	s.files[path] = shock
	if err := history.ImportWeek(t.Context(), s.url+path, checksumOf(shock), bytes.NewReader(shock)); !slices.Equal(heldCodes(err), []string{odomain.HoldPriceJump}) {
		t.Fatalf("past week = %v, want it held", err)
	}
	if _, err := s.accept(checksumOf(shock), odomain.HoldPriceJump); err != nil {
		t.Fatal(err)
	}
	s.work()
	if got := s.publishedWeeks(); got != "2025-11-09 2025-11-16" {
		t.Errorf("published weeks = %s, want both", got)
	}
	if n := count(t, pool, "SELECT count(*) FROM directory_stations"); n != 120 {
		t.Errorf("%d stations, want the 120 that were there", n)
	}
	if n := weekRows(t, pool, pastWeek); n != 300 {
		t.Errorf("%d prices, want the 300 of the known stations", n)
	}
}

func TestAnAcceptanceIsForTheShownReasonsOfOneFile(t *testing.T) {
	pool := freshPool(t)
	s := newSurveySource(t, pool)
	before := pastWeek.AddDate(0, 0, -7)
	good := s.publish(before, nationalPrices(t, before, 1))
	jump := s.publish(pastWeek, nationalPrices(t, pastWeek, 1.30))
	next := pastWeek.AddDate(0, 0, 7)
	cents := nationalWeek(t)
	changePrices(cents, "", 100)
	wrong := s.publish(next, nationalWorkbook(t, next, cents))
	for name, tc := range map[string]struct {
		checksum string
		reasons  []string
		want     error
	}{
		"another file":     {checksumOf([]byte("other")), []string{odomain.HoldPriceJump}, officialadapters.ErrNotHeld},
		"a published file": {good, []string{odomain.HoldPriceJump}, officialadapters.ErrNotHeld},
		"another reason":   {jump, []string{odomain.HoldRowDrop}, odomain.ErrOtherReasons},
		"one reason more":  {jump, []string{odomain.HoldPriceJump, odomain.HoldRowDrop}, odomain.ErrOtherReasons},
		"no reason":        {jump, nil, odomain.ErrOtherReasons},
		"never acceptable": {wrong, []string{odomain.HoldEmpty, odomain.HoldPriceRange}, odomain.ErrNeverAcceptable},
	} {
		if _, err := s.accept(tc.checksum, tc.reasons...); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM source_acceptances"); n != 0 {
		t.Errorf("%d acceptances were kept", n)
	}

	// A record for one reason does not open the file when another one is there.
	drop := pastWeek.AddDate(0, 0, 14)
	body := nationalWorkbook(t, drop, without(nationalWeek(t), func(_ int, row nationalRow) bool { return row.product == "ETANOL" }))
	if _, err := pool.Exec(t.Context(), `INSERT INTO source_acceptances (id, source, source_checksum, edition, reasons, note, operator_id)
		VALUES (gen_random_uuid(), 'anp-survey', $1, $2, '{row-drop}', 'only this one', 'op-7')`, checksumOf(body), drop.Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	s.publish(drop, body)
	if got := s.publishedWeeks(); got != "2025-11-09" {
		t.Errorf("published weeks = %s", got)
	}
}

func TestTwoOperatorsLeaveOneAcceptance(t *testing.T) {
	pool := freshPool(t)
	s := newSurveySource(t, pool)
	before := pastWeek.AddDate(0, 0, -7)
	s.publish(before, nationalPrices(t, before, 1))
	jump := s.publish(pastWeek, nationalPrices(t, pastWeek, 1.30))
	var wg sync.WaitGroup
	answers := make([]officialadapters.Accepted, 8)
	for i := range answers {
		wg.Go(func() {
			var err error
			if answers[i], err = s.accept(jump, odomain.HoldPriceJump); err != nil {
				t.Errorf("accept: %v", err)
			}
		})
	}
	wg.Wait()
	first := 0
	for _, answer := range answers {
		if answer.ID != answers[0].ID {
			t.Error("the operators got different records")
		}
		if !answer.Already {
			first++
		}
	}
	if first != 1 {
		t.Errorf("%d operators were told that they are the first", first)
	}
	if n := count(t, pool, "SELECT count(*) FROM source_acceptances"); n != 1 {
		t.Errorf("%d acceptances, want one", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM job_queue WHERE dedupe_key LIKE '%:accepted-%'"); n != 1 {
		t.Errorf("%d imports were queued, want one", n)
	}
	s.work()
	if got := s.publishedWeeks(); got != "2025-11-09 2025-11-16" {
		t.Errorf("published weeks = %s", got)
	}
}

func TestAcceptancesCannotBeChanged(t *testing.T) {
	pool := freshPool(t)
	insert := func(checksum, reasons, note string) error {
		_, err := pool.Exec(t.Context(), `INSERT INTO source_acceptances (id, source, source_checksum, edition, reasons, note, operator_id)
			VALUES (gen_random_uuid(), 'anp-survey', $1, '2025-11-16', $2::text[], $3, 'op-7')`, checksum, reasons, note)
		return err
	}
	good := checksumOf([]byte("sheet"))
	if err := insert(good, "{price-jump}", "the tax changed"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a second one":   insert(good, "{price-jump}", "again"),
		"no reason":      insert(good, "{}", "why not"),
		"an empty one":   insert(good, "{price-jump,NULL}", "why not"),
		"a bad checksum": insert("abc", "{price-jump}", "why not"),
		"no text":        insert(good, "{row-drop}", "  "),
	} {
		if err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	for _, statement := range []string{
		"UPDATE source_acceptances SET note = 'rewritten'", "DELETE FROM source_acceptances", "TRUNCATE source_acceptances",
		"DELETE FROM source_acceptances WHERE false",
	} {
		if _, err := pool.Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", statement, err)
		}
	}
}
