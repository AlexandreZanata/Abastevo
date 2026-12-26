//go:build integration

package sourcehealth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// world is a clock, a database on the login of the release script and one server that
// plays every source.
type world struct {
	*testing.T
	admin   *pgxpool.Pool
	pool    *pgxpool.Pool
	now     time.Time
	job     Job
	signals map[string]Signal

	mu    sync.Mutex
	asked map[string]int
	away  map[string]bool
}

func newWorld(t *testing.T) *world {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	w := &world{
		T: t, admin: f.Admin, pool: f.ScriptRuntimePool(t, role, secret, 2), now: date("2026-12-10").Add(11 * time.Hour),
		signals: map[string]Signal{}, asked: map[string]int{}, away: map[string]bool{},
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/")
		w.mu.Lock()
		defer w.mu.Unlock()
		w.asked[id]++
		if w.away[id] {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		for _, source := range Sources() {
			if source.ID == id {
				_, _ = io.WriteString(out, source.Ask.Marker+" and more")
			}
		}
	}))
	t.Cleanup(server.Close)
	w.job = Job{Pool: w.pool, Readers: map[string]Reader{}, Asker: asker(server), Now: func() time.Time { return w.now }}
	for _, source := range Sources() {
		w.signals[source.ID] = Signal{Served: true, EditionOn: date("2026-12-01")}
		if source.Ask != nil {
			local := *source.Ask
			local.URL, source.Ask = server.URL+"/"+source.ID, &local
		}
		w.job.sources = append(w.job.sources, source)
		w.job.Readers[source.ID] = Reader{Signal: func(context.Context, time.Time) (Signal, error) { return w.signals[source.ID], nil }}
	}
	return w
}

func (w *world) run() {
	w.Helper()
	if err := w.job.Handle(w.Context(), jobs.Job{}); err != nil {
		w.Fatal(err)
	}
}

func (w *world) check(id string) Check {
	w.Helper()
	listed, err := List(w.Context(), w.pool)
	if err != nil {
		w.Fatal(err)
	}
	for _, one := range listed {
		if one.Source.ID == id {
			return one.Check
		}
	}
	return Check{}
}

func (w *world) rows(where string) (n int) {
	w.Helper()
	if err := w.admin.QueryRow(w.Context(), "SELECT count(*) FROM source_checks WHERE "+where).Scan(&n); err != nil {
		w.Fatal(err)
	}
	return n
}

func TestEachSourceHasOneRowAndOneRequestADay(t *testing.T) {
	w := newWorld(t)
	w.signals[Quality] = Signal{Off: true}
	w.signals[Fines] = Signal{Off: true, Served: true, EditionOn: date("2025-01-01")}
	w.signals[Gazette], w.signals[ForumNews] = Signal{Off: true}, Signal{Off: true}
	w.run()
	w.run() // a second try on the same day asks nobody again
	if n := w.rows("checked_on = '2026-12-10'"); n != len(Sources()) || w.rows("TRUE") != n {
		t.Fatalf("%d rows for %d sources", n, len(Sources()))
	}
	for _, source := range Sources() {
		want := 0
		if source.Ask != nil && !w.signals[source.ID].Off {
			want = 1
		}
		if w.asked[source.ID] != want {
			t.Errorf("%s was asked %d times, want %d", source.ID, w.asked[source.ID], want)
		}
	}
	for id, want := range map[string]Check{
		Survey: {State: Healthy}, Quality: {State: Off, Reason: ReasonOff}, Fines: {State: Late, Reason: ReasonImportOff},
		Gazette: {State: Off, Reason: ReasonOff}, ForumNews: {State: Off, Reason: ReasonOff},
	} {
		if got := w.check(id); got.State != want.State || got.Reason != want.Reason {
			t.Errorf("%s: %s %q, want %s %q", id, got.State, got.Reason, want.State, want.Reason)
		}
	}
	// The import was switched on in the middle of the day.
	w.signals[Quality] = Signal{Served: true, EditionOn: date("2026-10-31")}
	w.run()
	if got := w.check(Quality); got.State != Healthy || w.asked[Quality] != 1 || !got.EditionOn.Equal(date("2026-10-31")) {
		t.Errorf("switched on: %s after %d requests, newest %s", got.State, w.asked[Quality], got.EditionOn)
	}
	// The next day has rows of its own.
	w.now = w.now.AddDate(0, 0, 1)
	w.run()
	if w.asked[Survey] != 2 || w.rows("source = 'anp-survey'") != 2 {
		t.Errorf("the next day: %d requests, %d rows", w.asked[Survey], w.rows("source = 'anp-survey'"))
	}
}

func TestASourceThatIsAwayIsAResult(t *testing.T) {
	w := newWorld(t)
	w.run()
	w.away[Tolls] = true
	for i, want := range []State{Healthy, Healthy, Unreachable, Unreachable} {
		w.now = w.now.AddDate(0, 0, 1)
		w.run()
		w.run() // the same day counts once
		if got := w.check(Tolls); got.State != want || got.FailedDays != i+1 {
			t.Errorf("day %d: %s with %d failed days, want %s", i+1, got.State, got.FailedDays, want)
		}
	}
	since := w.check(Tolls).Since
	w.away[Tolls] = false
	w.now = w.now.AddDate(0, 0, 1)
	w.run()
	if got := w.check(Tolls); got.State != Healthy || got.FailedDays != 0 || !since.Equal(date("2026-12-13")) {
		t.Errorf("back: %s with %d failed days, it was away since %s", got.State, got.FailedDays, since.Format(time.DateOnly))
	}
	if w.asked[Tolls] != 6 {
		t.Errorf("%d requests in six days", w.asked[Tolls])
	}
}

// The fault of one source keeps no other from its check, and the job says it failed.
func TestAFaultHereIsNotAStateOfTheSource(t *testing.T) {
	w := newWorld(t)
	w.job.Readers[Registry] = Reader{Signal: func(context.Context, time.Time) (Signal, error) { return Signal{}, errors.New("no such column") }}
	delete(w.job.Readers, Fines)
	err := w.job.Handle(t.Context(), jobs.Job{})
	if err == nil || !strings.Contains(err.Error(), "anp-registry: no such column") || !strings.Contains(err.Error(), Fines) {
		t.Errorf("err = %v", err)
	}
	if n := w.rows("source NOT IN ('anp-registry', 'anp-fines')"); n != len(Sources())-2 || w.rows("TRUE") != n {
		t.Errorf("%d other sources were checked, want %d", n, len(Sources())-2)
	}
	// A worker that stops in the middle leaves the rest for the next try.
	w.now = w.now.AddDate(0, 0, 1)
	stopped, cancel := context.WithCancel(t.Context())
	w.job.Readers[Cities] = Reader{Signal: func(context.Context, time.Time) (Signal, error) { cancel(); return Signal{Served: true}, nil }}
	if err := w.job.Handle(stopped, jobs.Job{}); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped worker: %v", err)
	}
	if n := w.rows("source = 'ibge-cities' AND checked_on = '2026-12-11'"); n != 0 {
		t.Error("a request that the worker gave up became a state")
	}
}

// The programs that load a source outside of the worker leave their last word.
func TestTheLastWordOfAnotherProgram(t *testing.T) {
	w := newWorld(t)
	for _, tc := range []struct {
		name, outcome, reason string
		age                   time.Duration
		state                 State
		want                  string
	}{
		{"nothing new", "ok", "", 10 * time.Hour, Healthy, ""},
		{"with a note", "ok", "stored-list", 10 * time.Hour, Healthy, "stored-list"},
		{"two days ago", "ok", "", 48 * time.Hour, Healthy, ""},
		{"silent for longer", "ok", "", 48*time.Hour + time.Second, Late, ReasonNotChecked},
		{"held", "held", "missing-column", 72 * time.Hour, Held, "missing-column"},
	} {
		if _, err := w.admin.Exec(t.Context(), `INSERT INTO source_reports (source, outcome, reason, edition, checked_at)
			VALUES ('anp-registry', $1, $2, '2026-12-10', $3) ON CONFLICT (source) DO UPDATE SET outcome = EXCLUDED.outcome,
			reason = EXCLUDED.reason, checked_at = EXCLUDED.checked_at`, tc.outcome, tc.reason, w.now.Add(-tc.age)); err != nil {
			t.Fatal(err)
		}
		w.run()
		if got := w.check(Registry); got.State != tc.state || got.Reason != tc.want {
			t.Errorf("%s: %s %q, want %s %q", tc.name, got.State, got.Reason, tc.state, tc.want)
		}
	}
}

func TestChecksAreKeptForFourHundredDays(t *testing.T) {
	w := newWorld(t)
	for _, age := range []int{399, 400, 401} {
		if _, err := w.admin.Exec(t.Context(), `INSERT INTO source_checks (source, checked_on, state, reason, since, edition, detail, answer,
			failure, failed_days, checked_at) VALUES ('left-the-list', '2026-12-10'::date - $1::int, 'HEALTHY', '', '2020-01-01', '', '', '', '', 0, now())`, age); err != nil {
			t.Fatal(err)
		}
	}
	w.run()
	if n := w.rows("source = 'left-the-list'"); n != 2 {
		t.Errorf("%d old rows stay, want the two of the last 400 days", n)
	}
	if listed, err := List(t.Context(), w.pool); err != nil || len(listed) != len(Sources()) {
		t.Errorf("a source that left the catalogue is shown: %d, %v", len(listed), err)
	}
}

// No text of a source reaches the tables, whatever a caller sends.
func TestTheTablesRefuseEverythingButCodes(t *testing.T) {
	w := newWorld(t)
	w.signals[Tolls] = Signal{Served: true, EditionOn: date("2026-12-01"), Edition: "edição\n<b>1</b>", Detail: strings.Repeat("ção ", 200)}
	w.run()
	var edition, detail string
	if err := w.admin.QueryRow(t.Context(), "SELECT edition, detail FROM source_checks WHERE source = 'road-tolls'").Scan(&edition, &detail); err != nil {
		t.Fatal(err)
	}
	if edition != "edi-o-b-1-/b-" || len(detail) > 300 {
		t.Errorf("edition %q, detail of %d", edition, len(detail))
	}
	for _, change := range []string{
		"state = 'BROKEN'", "reason = 'Not a code'", "state = 'LATE', reason = ''", "detail = E'two\nlines'", "detail = repeat('x', 301)",
		"edition = 'ção'", "since = checked_on + 1", "failed_days = 1", "failure = 'not-answering'", "answer = '<html>'",
	} {
		if _, err := w.admin.Exec(t.Context(), fmt.Sprintf("UPDATE source_checks SET %s WHERE source = 'road-tolls'", change)); err == nil {
			t.Errorf("the table took %s", change)
		}
	}
}

// An act or a file may be named with any mark; the name never keeps a source without
// its check of the day.
func TestAnEditionWithAnyMarkIsSaved(t *testing.T) {
	w := newWorld(t)
	for i, tc := range []struct{ edition, want string }{
		{"Portaria SUROC 22/2026", "Portaria SUROC 22/2026"},
		{"Portaria SUROC 23/2026 (retificada)", "Portaria SUROC 23/2026 -retificada-"},
		{"Resolução ANTT nº 6.076, de 2027; +5%", "Resolu-o ANTT n- 6.076- de 2027- -5-"},
		{strings.Repeat("(1) ", 40), strings.Repeat("-1- ", 15)},
	} {
		w.now = w.now.AddDate(0, 0, 1)
		w.signals[Freight] = Signal{Served: true, EditionOn: date("2026-12-01"), Edition: tc.edition}
		if err := w.job.Handle(t.Context(), jobs.Job{}); err != nil {
			t.Errorf("%q: %v", tc.edition, err)
		}
		if got := w.check(Freight); got.Edition != tc.want || !got.On.Equal(date("2026-12-11").AddDate(0, 0, i)) {
			t.Errorf("%q was saved as %q on %s", tc.edition, got.Edition, got.On.Format(time.DateOnly))
		}
	}
}
