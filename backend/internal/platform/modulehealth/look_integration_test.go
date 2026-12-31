//go:build integration

package modulehealth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// lab is a product with one module, whose facts the test changes, and a clock.
type lab struct {
	t      *testing.T
	pool   *pgxpool.Pool
	now    time.Time
	looker Looker
	told   []string
}

func newLab(t *testing.T, checks ...Check) *lab {
	t.Helper()
	l := &lab{t: t, pool: orgtest.New(t).Admin, now: time.Date(2026, 12, 30, 12, 1, 0, 0, time.UTC)}
	l.exec(`CREATE TABLE lab_facts (late BOOLEAN, seen TIMESTAMPTZ)`)
	contract := Contract{Module: "lab", Label: "Laboratório", Paths: []string{"/v1/lab"}, Jobs: []string{"lab-job"}, Checks: checks}
	if err := Validate([]Contract{contract}); err != nil {
		t.Fatal(err)
	}
	l.looker = Looker{Pool: l.pool, Contracts: []Contract{contract}, Revision: "abc123", Now: func() time.Time { return l.now },
		Changed: func(_ context.Context, f Finding, e Event) {
			l.told = append(l.told, fmt.Sprintf("%s/%s %s %s", f.Module, f.Signal, e, f.Level))
		}}
	return l
}

func (l *lab) exec(statement string, args ...any) {
	l.t.Helper()
	if _, err := l.pool.Exec(l.t.Context(), statement, args...); err != nil {
		l.t.Fatal(err)
	}
}

// look moves the clock by one interval first and gives what was told.
func (l *lab) look() string {
	l.t.Helper()
	l.now, l.told = l.now.Add(Interval), nil
	if err := l.looker.Look(l.t.Context()); err != nil {
		l.t.Fatal(err)
	}
	return strings.Join(l.told, "; ")
}

func (l *lab) answers(answered, failed int64) {
	l.exec(`INSERT INTO module_samples VALUES ($1, 'lab', $2, $3, 0, 0)
		ON CONFLICT (bucket, module) DO UPDATE SET answered = EXCLUDED.answered, failed = EXCLUDED.failed`,
		l.now.Add(Interval).Truncate(bucket), answered, failed)
}

func (l *lab) expect(what, got, want string) {
	l.t.Helper()
	if got != want {
		l.t.Errorf("%s: told %q, want %q", what, got, want)
	}
}

func (l *lab) number(question string) (n int) {
	l.t.Helper()
	if err := l.pool.QueryRow(l.t.Context(), question).Scan(&n); err != nil {
		l.t.Fatal(err)
	}
	return n
}

var lateCheck = Check{Name: "late", Rule: "B-BR-LAB-01", Says: "Algo atrasou.", Level: Degraded, Every: 5 * time.Minute, Count: "SELECT count(*) FROM lab_facts WHERE late"}

// B-BR-MODULE-04: answers open an incident at once and three clean looks close it.
func TestAnswersOpenAndCloseOneIncident(t *testing.T) {
	l := newLab(t)
	l.answers(100, 1)
	l.expect("one failure", l.look(), "")
	l.answers(100, 3)
	l.expect("a few failures", l.look(), "lab/http OPENED DEGRADED")
	l.answers(100, 100)
	l.expect("all fail", l.look(), "lab/http WORSE BROKEN")
	l.answers(100, 100)
	l.expect("still failing", l.look(), "")
	if open, _, err := Open(t.Context(), l.pool); err != nil || len(open) != 1 || open[0].Level != Broken {
		t.Fatalf("open incidents %+v, %v", open, err)
	}
	// The window holds the two looks before, so the end is seen after them.
	var closing []string
	for range 6 {
		l.answers(10, 0)
		if told := l.look(); told != "" {
			closing = append(closing, told)
		}
	}
	l.expect("the end", strings.Join(closing, "; "), "lab/http CLOSED HEALTHY")
	if n := l.number(`SELECT count(*) FROM module_incidents WHERE level = 'BROKEN' AND revision = 'abc123' AND closed_at > opened_at`); n != 1 {
		t.Fatalf("history has %d such incidents, want one with its worst level, its release and its end", n)
	}
	view, err := ReadOverview(t.Context(), l.pool, l.looker.Contracts, l.now)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Incidents) != 1 || view.Incidents[0].Label != "Laboratório" || view.LookedAt == nil || !view.LookedAt.Equal(l.now) {
		t.Fatalf("the page shows %+v", view)
	}
}

// B-BR-MODULE-04: a problem is on the page while it is open, however many others
// began and ended after it, and so is one that began long ago and ended just now.
func TestThePageShowsEveryOpenIncident(t *testing.T) {
	l := newLab(t)
	l.exec(`INSERT INTO module_incidents (id, module, signal, level, detail, revision, opened_at, closed_at)
		SELECT gen_random_uuid(), 'lab', 'old-' || n, 'BROKEN', '', '', $1::timestamptz - n * interval '20 days', NULL FROM generate_series(1, 2) n
		UNION ALL SELECT gen_random_uuid(), 'lab', 'ended-now', 'BROKEN', '', '', $1::timestamptz - interval '30 days', $1
		UNION ALL SELECT gen_random_uuid(), 'lab', 'http', 'DEGRADED', '', '', $1::timestamptz - n * interval '1 hour', $1::timestamptz - n * interval '1 minute' FROM generate_series(1, 60) n`, l.now)
	view, err := ReadOverview(t.Context(), l.pool, l.looker.Contracts, l.now)
	if err != nil {
		t.Fatal(err)
	}
	var open []string
	endedNow := false
	for i, incident := range view.Incidents {
		if incident.ClosedAt == nil {
			open = append(open, incident.Signal)
		}
		endedNow = endedNow || incident.Signal == "ended-now"
		if i > 0 && incident.OpenedAt.After(view.Incidents[i-1].OpenedAt) {
			t.Fatalf("incident %d began after the one above it", i)
		}
	}
	if want := []string{"old-1", "old-2"}; !slices.Equal(open, want) {
		t.Errorf("open on the page: %v, want %v", open, want)
	}
	if !endedNow {
		t.Error("the incident that ended last is not on the page")
	}
	if closed := len(view.Incidents) - len(open); closed != pageIncidents {
		t.Errorf("%d closed incidents, want the last %d", closed, pageIncidents)
	}
}

// B-BR-MODULE-04: a check needs two looks, and a question that fails says nothing.
func TestAQuestionThatFailsNeitherOpensNorCloses(t *testing.T) {
	l := newLab(t, lateCheck)
	l.expect("nothing late", l.look(), "")
	l.exec(`INSERT INTO lab_facts VALUES (true, NULL)`)
	l.expect("first time", l.look(), "")
	l.exec(`ALTER TABLE lab_facts RENAME TO lab_away`)
	for range 4 {
		l.expect("the table is away", l.look(), "")
	}
	if n := l.number(`SELECT count(*) FROM module_signals WHERE signal = 'late' AND look = 'UNKNOWN' AND detail = 'code=sql_42P01'`); n != 1 {
		t.Fatal("the failed look is not recorded with its code only")
	}
	l.exec(`ALTER TABLE lab_away RENAME TO lab_facts`)
	l.expect("second time", l.look(), "lab/late OPENED DEGRADED")
	l.exec(`DELETE FROM lab_facts`)
	l.expect("one clean look", l.look(), "")
	l.exec(`ALTER TABLE lab_facts RENAME TO lab_away`)
	l.expect("away again", l.look(), "")
	l.exec(`ALTER TABLE lab_away RENAME TO lab_facts`)
	l.expect("two clean looks", l.look(), "")
	l.expect("three clean looks", l.look(), "lab/late CLOSED HEALTHY")
}

// The last time of something that must keep happening; no row means that nothing
// is expected.
func TestSilenceIsAnIncidentOnlyWhenSomethingIsExpected(t *testing.T) {
	l := newLab(t, Check{Name: "silent", Rule: "B-BR-LAB-02", Says: "Parou.", Level: Broken, Every: 5 * time.Minute,
		Last: "SELECT max(seen) FROM lab_facts", Limit: time.Hour})
	l.expect("switched off", l.look()+l.look(), "")
	l.exec(`INSERT INTO lab_facts VALUES (false, $1)`, l.now)
	l.expect("on time", l.look(), "")
	l.now = l.now.Add(time.Hour)
	l.expect("silent", l.look()+l.look(), "lab/silent OPENED BROKEN")
}

// B-BR-MODULE-02, B-BR-MODULE-03: jobs that gave up or that nobody takes, also of
// a kind that no contract names. A reviewed job is not told again.
func TestJobsThatGaveUpOrWaitTooLong(t *testing.T) {
	l := newLab(t)
	job := func(kind, status string, attempts int, due time.Duration) {
		l.exec(`INSERT INTO job_queue (id, kind, status, attempts, lease_token, not_before, last_error)
			VALUES (gen_random_uuid(), $1, $2, $3, 7, $4, 'synthetic text of a fault')`, kind, status, attempts, l.now.Add(due))
	}
	job("lab-job", "queued", 0, 5*time.Minute) // due now, taken in time
	job("lab-job", "queued", 1, 24*time.Hour)
	l.expect("normal work", l.look()+l.look(), "")
	l.exec(`UPDATE job_queue SET status = 'done' WHERE attempts = 0`)
	job("new-product", "queued", 0, -time.Hour)
	l.expect("late work of a new product", l.look()+l.look(), "new-product/jobs OPENED DEGRADED")
	for range 3 {
		job("lab-job", "dead", 5, -time.Minute)
	}
	l.expect("three gave up", l.look()+l.look(), "lab/jobs OPENED BROKEN")
	l.exec(`INSERT INTO job_dead_acknowledgements (job_id, lease_token, kind, reason, operator_id) SELECT id, lease_token, kind, 'reviewed by a person', 'tester' FROM job_queue WHERE status = 'dead'`)
	l.expect("reviewed by a person", l.look()+l.look()+l.look(), "lab/jobs CLOSED HEALTHY")
	if n := l.number(`SELECT count(*) FROM module_signals WHERE signal = 'jobs' AND detail LIKE '%synthetic%'`); n != 0 {
		t.Fatal("a detail holds the text of a job")
	}
}

// B-BR-MODULE-05: a question cannot write and cannot last.
func TestAQuestionOnlyReadsAndEnds(t *testing.T) {
	l := newLab(t)
	l.exec(`CREATE FUNCTION lab_write() RETURNS bigint LANGUAGE sql AS $$ INSERT INTO lab_facts VALUES (true, NULL) RETURNING 1::bigint $$`)
	l.exec(`CREATE FUNCTION lab_wait() RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM (SELECT pg_sleep(30)) s $$`)
	for name, want := range map[string]string{"lab_write": "code=sql_25006", "lab_wait": "code=sql_57014"} {
		check := lateCheck
		check.Count = "SELECT " + name + "()"
		start := time.Now()
		found := l.looker.ask(t.Context(), "lab", check, l.now)
		if found.Level != Unknown || found.Detail != want || time.Since(start) > 6*time.Second {
			t.Errorf("%s: %+v after %s, want %s", name, found, time.Since(start), want)
		}
	}
	if n := l.number(`SELECT count(*) FROM lab_facts`); n != 0 {
		t.Fatal("a question wrote")
	}
}

// B-BR-MODULE-09: every question of the product runs on the migrated database with
// the login of the worker, and an empty product breaks none of them.
func TestEveryContractCanBeAsked(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 4), Contracts: Contracts(), Now: time.Now}
	found, err := looker.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, one := range found {
		if one.Says != "" {
			asked++
		}
		if one.Level != Healthy {
			t.Errorf("%s/%s: %s %s", one.Module, one.Signal, one.Level, one.Detail)
		}
	}
	if asked < 100 {
		t.Fatalf("only %d questions were asked", asked)
	}
}

// B-BR-MODULE-09: the rows of a company are hidden outside of it.
func TestAQuestionInsideEachCompany(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 2)}
	check := Check{Name: "companies", Level: Broken, Count: "SELECT count(*) FROM organizations"}
	if found := looker.ask(t.Context(), "lab", check, time.Now()); found.Detail != "rows=0" {
		t.Fatalf("outside: %+v", found)
	}
	check.EachCompany = true
	want := fmt.Sprintf("rows=%d", len(f.Organizations))
	if found := looker.ask(t.Context(), "lab", check, time.Now()); found.Detail != want || len(f.Organizations) < 2 {
		t.Fatalf("inside: %+v, want %s", found, want)
	}
}

// B-BR-MODULE-08: the check after a release sees everything and writes nothing.
func TestInspectWritesNothing(t *testing.T) {
	l := newLab(t, lateCheck)
	l.exec(`INSERT INTO lab_facts VALUES (true, NULL)`)
	found, err := l.looker.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]Level{}
	for _, one := range found {
		seen[one.Signal] = one.Level
	}
	if len(seen) != 3 || seen["late"] != Degraded || seen["http"] != Healthy || seen["jobs"] != Healthy {
		t.Fatalf("saw %v", seen)
	}
	if n := l.number(`SELECT (SELECT count(*) FROM module_signals) + (SELECT count(*) FROM module_incidents)`); n != 0 {
		t.Fatal("it wrote")
	}
}

// Two workers live side by side during a release: only one of them looks.
func TestOneLookAtATime(t *testing.T) {
	l := newLab(t)
	tx, err := l.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(540001)`); err != nil {
		t.Fatal(err)
	}
	l.answers(10, 10)
	l.expect("the other one looks", l.look(), "")
	if err := errors.Join(tx.Rollback(t.Context())); err != nil {
		t.Fatal(err)
	}
	l.expect("free", l.look(), "lab/http OPENED BROKEN")
}

// The counts of the API wait for a database that is away and are not lost.
func TestSamplesWaitForTheDatabase(t *testing.T) {
	l := newLab(t)
	s := NewSampler(l.looker.Contracts)
	s.now = func() time.Time { return l.now }
	s.counts["lab"], s.since = &sample{answered: 4, failed: 1}, l.now
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Flush(gone, l.pool); err == nil {
		t.Fatal("stored without a database")
	}
	s.counts["lab"].answered++
	for range 2 {
		if err := s.Flush(t.Context(), l.pool); err != nil {
			t.Fatal(err)
		}
	}
	if n := l.number(`SELECT answered * 10 + failed FROM module_samples`); n != 51 {
		t.Fatalf("stored %d, want 5 answers and 1 failure once", n)
	}
	s.counts["lab"], s.since = &sample{answered: 1}, l.now.Add(-time.Hour)
	if s.Flush(gone, l.pool) == nil || len(s.counts) != 0 {
		t.Fatal("old counts would be told in the wrong five minutes")
	}
}
