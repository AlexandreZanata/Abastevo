//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type world struct {
	*testing.T
	adapters.Store
	process string
}

// newWorld applies only the migration of the defence: it needs no other table.
func newWorld(t *testing.T) *world {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	location, err := url.Parse(dsn)
	if err != nil || location.Hostname() != "127.0.0.1" {
		t.Fatal("explicit disposable loopback PostGIS DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("disposable database unavailable")
	}
	name := pgx.Identifier{fmt.Sprintf("defense_test_%d", time.Now().UnixNano())}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	location.Path = "/" + name[0]
	pool, err := pgxpool.New(ctx, location.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	schema, err := dbmigrations.Files.ReadFile("000491_defense.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(schema)); err != nil {
		t.Fatal(err)
	}
	return &world{T: t, Store: adapters.Store{Pool: pool}, process: id(t)}
}

func id(t testing.TB) string {
	t.Helper()
	v, err := jobs.NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (w *world) must(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

func (w *world) exec(sql string, args ...any) {
	w.Helper()
	_, err := w.Pool.Exec(w.Context(), sql, args...)
	w.must(err)
}

func (w *world) tx(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(w.Context(), w.Pool, do)
}

func (w *world) report(process, server string, mode domain.Mode) {
	w.Helper()
	w.must(w.Report(w.Context(), application.Report{Instance: process, Server: server, Started: time.Now(), Mode: mode, Why: "chosen", Revision: 1,
		Status: domain.Snapshot{Minutes: []domain.Minute{}}}))
}

func (w *world) open(rule domain.Rule, severity domain.Severity) domain.Incident {
	w.Helper()
	i := domain.Incident{ID: id(w), Rule: rule, Severity: severity, Opened: time.Now().Add(-5 * time.Minute), Last: time.Now(), Count: 900, Limit: 600, Minutes: 1, Clients: 1,
		Regions: map[string]int{"SP": 1}, Suspects: []domain.Suspect{{Ref: "0a1b2c3d", Region: "SP", Count: 900}}}
	w.must(w.SaveIncident(w.Context(), w.process, "primary", i))
	return i
}

func TestIncidentKeepsWhatBelongsToOthers(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	i := w.open(domain.Flood, domain.Medium)
	w.must(w.tx(func(tx pgx.Tx) error { _, err := w.Judge(ctx, tx, i.ID, "false_alarm"); return err }))
	w.must(w.Answered(ctx, i.ID, "go", domain.Answer{Cause: "busy_day", Advice: "wait", Confidence: 70}))
	i.Count, i.Severity, i.Closed, i.Reason = 1200, domain.High, time.Now(), "quiet"
	w.must(w.SaveIncident(ctx, w.process, "primary", i))
	list, err := w.Incidents(ctx, nil, 5)
	w.must(err)
	if len(list) != 1 || list[0].Count != 1200 || list[0].Verdict != "false_alarm" || list[0].AI.Cause != "busy_day" || list[0].ClosedAt == nil || list[0].Severity != "high" ||
		!list[0].CanSlow || list[0].Suspects[0].Ref != "0a1b2c3d" || list[0].Regions["SP"] != 1 {
		t.Fatalf("%+v", list)
	}
	if one, err := w.Incident(ctx, i.ID); err != nil || one.ID != i.ID || one.Count != 1200 {
		t.Fatalf("%+v %v", one, err)
	}
	if _, err := w.Incident(ctx, id(t)); !errors.Is(err, adapters.ErrNotFound) {
		t.Fatalf("an unknown incident: %v", err)
	}
	// Another process cannot write over it.
	i.Count = 1
	w.must(w.SaveIncident(ctx, id(t), "follower", i))
	if list, err = w.Incidents(ctx, nil, 5); err != nil || list[0].Count != 1200 || list[0].Server != "primary" {
		t.Fatalf("%+v %v", list, err)
	}
	// Pages do not repeat and do not skip.
	for range 4 {
		w.open(domain.Probing, domain.Low)
	}
	seen := map[string]bool{}
	var before *adapters.Before
	for {
		page, err := w.Incidents(ctx, before, 2)
		w.must(err)
		if len(page) == 0 {
			break
		}
		for _, i := range page {
			if seen[i.ID] {
				t.Fatal("repeated")
			}
			seen[i.ID] = true
		}
		before = &adapters.Before{At: page[len(page)-1].OpenedAt, ID: page[len(page)-1].ID}
	}
	if len(seen) != 5 {
		t.Fatalf("%d incidents", len(seen))
	}
}

// B-BR-DEF-02, -18: the revision protects a change, never the way out.
func TestOwnerChoiceAndLocalStop(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	first, err := w.Settings(ctx)
	if err != nil || first.Mode != domain.Off || first.AI {
		t.Fatalf("it does not start off: %+v %v", first, err)
	}
	choose := func(mode domain.Mode, seen int64) (after adapters.Chosen, err error) {
		err = w.tx(func(tx pgx.Tx) error { _, after, err = w.Choose(ctx, tx, mode, seen); return err })
		return after, err
	}
	// The AI is a choice of its own: no new revision, no notice, no mode.
	w.must(w.tx(func(tx pgx.Tx) error {
		before, after, err := w.SwitchAI(ctx, tx, true)
		if before.AI || !after.AI || after.Mode != "off" || after.Revision != first.Revision {
			t.Errorf("%+v %+v", before, after)
		}
		return err
	}))
	if s, err := w.Settings(ctx); err != nil || !s.AI || s.Mode != domain.Off || s.Revision != first.Revision {
		t.Fatalf("%+v %v", s, err)
	}
	if _, told, err := w.ChangeToNotice(ctx); err != nil || told {
		t.Fatal("a change of the AI looks like a change of mode", err)
	}
	second, err := choose(domain.Act, first.Revision)
	if err != nil || second.Revision != first.Revision+1 || second.Mode != "act" || !second.AI {
		t.Fatalf("%+v %v", second, err)
	}
	if _, err := choose(domain.Suggest, first.Revision); !errors.Is(err, adapters.ErrStale) {
		t.Fatalf("an old screen: %v", err)
	}
	if s, ok, err := w.ChangeToNotice(ctx); err != nil || !ok || s.Mode != domain.Act || s.ChangedBy != "backoffice" {
		t.Fatalf("%+v %v %v", s, ok, err)
	}
	w.must(w.NoticedChange(ctx, second.Revision))
	if _, ok, err := w.ChangeToNotice(ctx); ok || err != nil {
		t.Fatal("the same change is told twice", err)
	}
	if third, err := choose(domain.Off, first.Revision); err != nil || third.Mode != "off" {
		t.Fatalf("an old screen could not turn it off: %v", err)
	}
	fourth, err := choose(domain.Observe, second.Revision+1)
	w.must(err)
	for range 2 { // no second revision
		if revision, err := w.StopEverywhere(ctx); err != nil || revision != fourth.Revision+1 {
			t.Fatalf("%d after %d: %v", revision, fourth.Revision, err)
		}
	}
	if s, err := w.Settings(ctx); err != nil || s.Mode != domain.Off || s.ChangedBy != "server" || s.Revision != fourth.Revision+1 {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestOrdersReachOnlyTheirProcessAndExpire(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	other := id(t)
	w.report(w.process, "primary", domain.Act)
	i := w.open(domain.Guessing, domain.Medium)
	var approve, all int64
	w.must(w.tx(func(tx pgx.Tx) (err error) { approve, err = w.Approve(ctx, tx, i.ID, []string{"0a1b2c3d"}); return err }))
	w.must(w.tx(func(tx pgx.Tx) (err error) { all, err = w.Ask(ctx, tx, application.OrderReleaseAll); return err }))
	w.must(w.tx(func(tx pgx.Tx) error { _, err := w.Ask(ctx, tx, application.TestAI); return err }))
	mine, err := w.Orders(ctx, w.process, 0)
	if err != nil || len(mine) != 2 || mine[0].ID != approve || mine[0].Incident != i.ID || mine[0].Refs[0] != "0a1b2c3d" || mine[1].ID != all {
		t.Fatalf("%+v %v", mine, err)
	}
	if theirs, err := w.Orders(ctx, other, 0); err != nil || len(theirs) != 1 || theirs[0].ID != all {
		t.Fatalf("%+v %v", theirs, err)
	}
	if again, err := w.Orders(ctx, w.process, all); err != nil || len(again) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
	// Both processes answer at the same time, and an answer outlives them.
	var wg sync.WaitGroup
	for process, server := range map[string]string{w.process: "primary", other: "follower"} {
		wg.Go(func() {
			if err := w.AnswerOrder(ctx, all, process, server, server+"_result"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	w.exec("DELETE FROM defense_instances")
	if got, err := w.Overview(ctx); err != nil || len(got.Orders) != 3 || fmt.Sprint(got.Orders[1].Answers) != "[{primary primary_result} {follower follower_result}]" || len(got.Orders[2].Answers) != 0 {
		t.Fatalf("%+v %v", got.Orders, err)
	}
	w.report(w.process, "primary", domain.Act)
	w.exec("UPDATE defense_orders SET created_at = now() - interval '1 hour', expires_at = now() - interval '1 second'")
	if late, err := w.Orders(ctx, w.process, 0); err != nil || len(late) != 0 {
		t.Fatalf("an old order still counts: %+v %v", late, err)
	}
	for name, do := range map[string]struct {
		run  func(tx pgx.Tx) error
		want error
	}{
		"unknown incident": {func(tx pgx.Tx) error { _, err := w.Approve(ctx, tx, other, []string{"0a1b2c3d"}); return err }, adapters.ErrNotFound},
		"rule that never acts": {func(tx pgx.Tx) error {
			_, err := w.Approve(ctx, tx, w.open(domain.Overload, domain.High).ID, []string{"0a1b2c3d"})
			return err
		}, adapters.ErrState},
		"unknown process":  {func(tx pgx.Tx) error { _, err := w.Release(ctx, tx, other, "0a1b2c3d"); return err }, adapters.ErrNotFound},
		"unknown question": {func(tx pgx.Tx) error { return w.Diagnose(ctx, tx, other) }, adapters.ErrNotFound},
		"unknown verdict":  {func(tx pgx.Tx) error { _, err := w.Judge(ctx, tx, other, "real"); return err }, adapters.ErrNotFound},
	} {
		if err := w.tx(do.run); !errors.Is(err, do.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.exec("UPDATE defense_incidents SET closed_at = now(), close_reason = 'quiet'")
	if err := w.tx(func(tx pgx.Tx) error { _, err := w.Approve(ctx, tx, i.ID, []string{"0a1b2c3d"}); return err }); !errors.Is(err, adapters.ErrState) {
		t.Fatalf("a closed incident: %v", err)
	}
}

func TestUrgentNoticeIsClaimedOnceAndRetriedAfterALease(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	i := w.open(domain.Overload, domain.High)
	w.open(domain.Probing, domain.Low)
	var wg sync.WaitGroup
	claimed := make(chan application.UrgentIncident, 16)
	for range 8 {
		wg.Go(func() {
			list, err := w.ClaimUrgent(ctx)
			if err != nil {
				t.Error(err)
			}
			for _, u := range list {
				claimed <- u
			}
		})
	}
	wg.Wait()
	if len(claimed) != 1 || (<-claimed).ID != i.ID {
		t.Fatal("not claimed exactly once")
	}
	w.exec("UPDATE defense_incidents SET notice_lease = now() - interval '1 second' WHERE id = $1", i.ID)
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 1 {
		t.Fatalf("a failed notice is lost: %+v %v", list, err)
	}
	w.must(w.Noticed(ctx, i.ID, domain.High, false))
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 0 {
		t.Fatalf("told twice: %+v %v", list, err)
	}
	i.Severity = domain.Critical
	w.must(w.SaveIncident(ctx, w.process, "primary", i))
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 1 || list[0].Severity != domain.Critical {
		t.Fatalf("a worse incident is not told: %+v %v", list, err)
	}
	// The limit is news of its own, also for the highest severity.
	w.must(w.Noticed(ctx, i.ID, domain.Critical, false))
	i.LimitHit = true
	w.must(w.SaveIncident(ctx, w.process, "primary", i))
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 1 || !list[0].LimitHit {
		t.Fatalf("a limit reached later is not told: %+v %v", list, err)
	}
	w.must(w.Noticed(ctx, i.ID, domain.Critical, true))
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 0 {
		t.Fatalf("the limit is told twice: %+v %v", list, err)
	}
}

// What counts is the last sign: an incident of two days that gets worse now is
// told, and one that ended long ago is not.
func TestNoticesFollowTheLastSign(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.open(domain.FloodSpread, domain.High)
	w.open(domain.Flood, domain.Medium)
	w.exec("UPDATE defense_incidents SET opened_at = now() - interval '2 days'")
	if list, err := w.ClaimUrgent(ctx); err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if list, err := w.ClaimDigest(ctx); err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	w.exec("UPDATE defense_incidents SET last_at = now() - interval '25 hours', notice_lease = NULL")
	w.exec("UPDATE defense_settings SET digest_at = '-infinity'")
	urgent, err := w.ClaimUrgent(ctx)
	w.must(err)
	digest, err := w.ClaimDigest(ctx)
	if err != nil || len(urgent)+len(digest) != 0 {
		t.Fatalf("%+v %+v %v", urgent, digest, err)
	}
}

func TestDigestOfMediumIncidents(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if list, err := w.ClaimDigest(ctx); err != nil || len(list) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	i := w.open(domain.Flood, domain.Medium)
	if list, err := w.ClaimDigest(ctx); err != nil || len(list) != 1 || list[0].ID != i.ID {
		t.Fatalf("%+v %v", list, err)
	}
	if list, err := w.ClaimDigest(ctx); err != nil || len(list) != 0 {
		t.Fatalf("a second summary in six hours: %+v %v", list, err)
	}
}

func TestSilentAndLostProcesses(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.report(w.process, "follower", domain.Observe)
	i := w.open(domain.Flood, domain.Medium)
	w.must(w.CloseOrphans(ctx))
	if list, _ := w.Incidents(ctx, nil, 1); list[0].ClosedAt != nil {
		t.Fatal("the incident of a living process was closed")
	}
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '6 minutes'")
	w.must(w.CloseOrphans(ctx))
	if list, _ := w.Incidents(ctx, nil, 1); list[0].ClosedAt == nil || list[0].CloseReason != "restart" {
		t.Fatalf("%+v", list)
	}
	silent, err := w.ClaimSilent(ctx)
	if err != nil || len(silent) != 1 || silent[0].Server != "follower" {
		t.Fatalf("%+v %v", silent, err)
	}
	if again, err := w.ClaimSilent(ctx); err != nil || len(again) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
	w.must(w.SilenceNotNoticed(ctx, w.process))
	// A process that took its place means a restart, not silence.
	w.report(id(t), "follower", domain.Observe)
	if again, err := w.ClaimSilent(ctx); err != nil || len(again) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
	servers := func() (out string) {
		got, err := w.Overview(ctx)
		w.must(err)
		for _, s := range got.Servers {
			out += fmt.Sprintf("%s %v", s.Server, s.Fresh)
			if s.Ended {
				out += " ended"
			}
			out += ","
		}
		return out
	}
	if got := servers(); got != "follower true," {
		t.Fatalf("the replaced process still shows: %s", got)
	}
	left, held := id(t), domain.Incident{ID: id(t), Rule: domain.Flood, Opened: time.Now(), Last: time.Now(), Limit: 1, Minutes: 1, Regions: map[string]int{}}
	w.report(left, "primary", domain.Observe)
	w.must(w.SaveIncident(ctx, left, "primary", held))
	w.must(w.Leave(ctx, left))
	// A server without a process stays in sight and is told as silent.
	if got := servers(); got != "primary false ended,follower true," {
		t.Fatalf("a server vanished: %s", got)
	}
	w.must(w.CloseOrphans(ctx))
	if list, _ := w.Incidents(ctx, nil, 1); list[0].ID != held.ID || list[0].CloseReason != "restart" {
		t.Fatalf("the incident of a process that ended stays open: %+v", list[0])
	}
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '2 days'")
	w.must(w.Purge(ctx))
	if got := servers(); got != "primary false ended,follower false," {
		t.Fatalf("a lost server vanished after a day: %s", got)
	}
	// Two lost processes of one server are one notice.
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '1 hour', silence_noticed = false")
	w.report(id(t), "primary", domain.Observe)
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '10 minutes' WHERE reported_at > now() - interval '1 minute'")
	if silent, err = w.ClaimSilent(ctx); err != nil || len(silent) != 2 || silent[0].Server == silent[1].Server {
		t.Fatalf("%+v %v", silent, err)
	}
	// The lost process comes back with the same incident.
	w.must(w.SaveIncident(ctx, w.process, "follower", i))
	if list, _ := w.Incidents(ctx, nil, 2); list[1].ID != i.ID || list[1].ClosedAt != nil {
		t.Fatal("the incident stays closed")
	}
}

// B-BR-DEF-14: workers that ask together cannot pass a ceiling.
func TestSpendingCeilingHoldsUnderConcurrency(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	r := application.Reservation{Provider: "go", WorstMicro: 1000, DailyMicro: 10_500, MonthlyMicro: 1_000_000, Calls: 100}
	var wg sync.WaitGroup
	granted := make(chan time.Time, 60)
	for range 60 {
		wg.Go(func() {
			day, ok, err := w.Reserve(ctx, r)
			if err != nil {
				t.Error(err)
			}
			if ok {
				granted <- day
			}
		})
	}
	wg.Wait()
	if len(granted) != 10 {
		t.Fatalf("%d calls for a ceiling of 10", len(granted))
	}
	day := <-granted
	ask := func(r application.Reservation) bool {
		_, ok, err := w.Reserve(ctx, r)
		w.must(err)
		return ok
	}
	// What was not spent comes back.
	w.must(w.Settle(ctx, "go", day, -900))
	if !ask(r) || ask(r) {
		t.Fatal("the unused part did not come back once")
	}
	few := r
	few.Provider, few.Calls = "few", 2
	for n := range few.Calls {
		if !ask(few) {
			t.Fatalf("call %d refused before the ceiling", n+1)
		}
	}
	if ask(few) {
		t.Fatal("the number of calls has no ceiling")
	}
	// The month counts the days before.
	w.exec("INSERT INTO defense_ai_spending (provider, day, calls, cost_micro) SELECT 'month', d::date, 1, 400 FROM generate_series(date_trunc('month', now() AT TIME ZONE 'UTC'), (now() AT TIME ZONE 'UTC')::date - 1, '1 day') d")
	var before int64
	w.must(w.Pool.QueryRow(ctx, "SELECT coalesce(sum(cost_micro), 0) FROM defense_ai_spending WHERE provider = 'month'").Scan(&before))
	month := application.Reservation{Provider: "month", WorstMicro: 1000, DailyMicro: 50_000, MonthlyMicro: before + 1500, Calls: 100}
	if !ask(month) || ask(month) {
		t.Fatal("the month has no ceiling")
	}
	// A provider that charged more than the worst case stops for the day.
	halt := r
	halt.Provider = "halt"
	if !ask(halt) {
		t.Fatal("refused")
	}
	w.must(w.Settle(ctx, "halt", day, 1))
	if ask(halt) {
		t.Fatal("it goes on with a provider that charges too much")
	}
}

func TestQuestionIsAskedOnce(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.report(w.process, "primary", domain.Observe)
	i := w.open(domain.Flood, domain.Medium)
	w.open(domain.Probing, domain.Low)
	if _, ok, err := w.ClaimQuestion(ctx, false); ok || err != nil {
		t.Fatal("asked while the diagnosis is off", err)
	}
	q, ok, err := w.ClaimQuestion(ctx, true)
	if err != nil || !ok || q.ID != i.ID || q.Owner {
		t.Fatalf("%+v %v %v", q, ok, err)
	}
	raw, err := json.Marshal(q.Facts)
	w.must(err)
	if q.Facts.TimesOver != 2 {
		t.Errorf("900 of 600: %d", q.Facts.TimesOver)
	}
	// The limit is private, and the highest count would give it away.
	for _, private := range []string{"0a1b2c3d", w.process, i.ID, "primary", "900", "600"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("the question carries %s: %s", private, raw)
		}
	}
	if q.Facts.OtherRules[0] != "probing" || q.Facts.States["SP"] != 1 {
		t.Fatalf("%+v", q.Facts)
	}
	if _, ok, _ := w.ClaimQuestion(ctx, true); ok {
		t.Fatal("the same question again")
	}
	if err := w.tx(func(tx pgx.Tx) error { return w.Diagnose(ctx, tx, i.ID) }); !errors.Is(err, adapters.ErrState) {
		t.Fatalf("a question on its way: %v", err)
	}
	w.exec("UPDATE defense_incidents SET ai_at = now() - interval '11 minutes'")
	w.must(w.GiveUp(ctx))
	if _, ok, _ := w.ClaimQuestion(ctx, true); ok {
		t.Fatal("a lost question is paid again")
	}
	// The worker was away when the owner asked: the owner may ask again.
	w.must(w.tx(func(tx pgx.Tx) error { return w.Diagnose(ctx, tx, i.ID) }))
	w.exec("UPDATE defense_incidents SET ai_at = now() - interval '16 minutes' WHERE ai_state = 'wanted'")
	w.must(w.GiveUp(ctx))
	failure := ""
	w.must(w.Pool.QueryRow(ctx, "SELECT ai_state || ' ' || ai_failure FROM defense_incidents WHERE id = $1", i.ID).Scan(&failure))
	if failure != "failed not_asked" {
		t.Fatal(failure)
	}
	w.must(w.tx(func(tx pgx.Tx) error { return w.Diagnose(ctx, tx, i.ID) }))
	if q, ok, err := w.ClaimQuestion(ctx, false); err != nil || !ok || !q.Owner {
		t.Fatalf("the owner's question: %+v %v %v", q, ok, err)
	}
	w.must(w.NotAnswered(ctx, i.ID, "ceiling"))
	i.Severity = domain.High
	w.must(w.SaveIncident(ctx, w.process, "primary", i))
	if q, ok, _ := w.ClaimQuestion(ctx, true); !ok || q.Facts.Severity != "high" {
		t.Fatal("a worse incident gets no new question")
	}
}

func TestTestOrderIsDoneOnce(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.must(w.tx(func(tx pgx.Tx) error { _, err := w.Ask(ctx, tx, application.TestNotice); return err }))
	order, ok, err := w.ClaimTest(ctx, application.TestNotice)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok, err := w.ClaimTest(ctx, application.TestNotice); ok || err != nil {
		t.Fatal("twice", err)
	}
	w.must(w.GiveUp(ctx))
	if got, err := w.Overview(ctx); err != nil || got.Orders[0].Result != "running" {
		t.Fatalf("%+v %v", got.Orders, err)
	}
	w.exec("UPDATE defense_orders SET result_at = now() - interval '11 minutes'")
	w.must(w.GiveUp(ctx))
	if got, err := w.Overview(ctx); err != nil || got.Orders[0].Result != "interrupted" {
		t.Fatalf("a test runs for ever: %+v %v", got.Orders, err)
	}
	w.must(w.FinishTest(ctx, order, "sent"))
	got, err := w.Overview(ctx)
	if err != nil || len(got.Orders) != 1 || got.Orders[0].Result != "sent" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestOverviewAndRetention(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	got, err := w.Overview(ctx)
	if err != nil || got.Settings.Mode != "off" || got.Worker.Fresh || got.Servers == nil || got.Open == nil || got.Orders == nil || got.Worker.Providers == nil {
		t.Fatalf("an empty database: %+v %v", got, err)
	}
	w.report(w.process, "primary", domain.Act)
	w.open(domain.Flood, domain.Medium)
	w.must(w.Working(ctx, application.KeeperState{Notices: true, Providers: []application.ProviderState{{Name: "go", DailyUSD: 0.05, MonthlyUSD: 1, DailyCalls: 20}}}))
	if _, ok, err := w.Reserve(ctx, application.Reservation{Provider: "go", WorstMicro: 1500, DailyMicro: 50_000, MonthlyMicro: 1_000_000, Calls: 20}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	got, err = w.Overview(ctx)
	if err != nil || len(got.Servers) != 1 || !got.Servers[0].Fresh || got.Servers[0].Mode != "act" || len(got.Open) != 1 || !got.Worker.Fresh || !got.Worker.Notices ||
		got.Worker.Providers[0].TodayUSD != 0.0015 || got.Worker.Providers[0].CallsToday != 1 || got.Tally.Unjudged != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if n, err := w.OpenIncidents(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	// B-BR-DEF-15: an incident stays 180 days after its end, and one without an
	// end stays whatever its age.
	for _, younger := range []string{"opened_at = now() - interval '400 days'", "closed_at = now() - interval '179 days 23 hours', close_reason = 'quiet'"} {
		w.exec("UPDATE defense_incidents SET " + younger)
		w.must(w.Purge(ctx))
		var kept int
		w.must(w.Pool.QueryRow(ctx, "SELECT count(*) FROM defense_incidents").Scan(&kept))
		if kept != 1 {
			t.Fatalf("the purge took an incident with %s", younger)
		}
	}
	w.exec("UPDATE defense_incidents SET closed_at = now() - interval '180 days 1 hour'")
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '2 days'")
	w.exec("INSERT INTO defense_ai_spending (provider, day) VALUES ('old', now()::date - 500)")
	w.must(w.Purge(ctx))
	var incidents, processes, spending int
	w.must(w.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM defense_incidents), (SELECT count(*) FROM defense_instances), (SELECT count(*) FROM defense_ai_spending)").Scan(&incidents, &processes, &spending))
	if incidents != 0 || processes != 1 || spending != 1 { // the last process of a server stays a month
		t.Fatal(incidents, processes, spending)
	}
	w.exec("UPDATE defense_instances SET reported_at = now() - interval '31 days'")
	w.must(w.Purge(ctx))
	if got, err := w.Overview(ctx); err != nil || len(got.Servers) != 0 {
		t.Fatalf("%+v %v", got.Servers, err)
	}
}

// DEF-15: an incident is kept for 180 days after it ends, and while it is open.
func TestPurgeKeepsAnIncidentFor180Days(t *testing.T) {
	w := newWorld(t)
	kept, gone, open := w.open(domain.Flood, domain.Medium), w.open(domain.Harvest, domain.Medium), w.open(domain.Probing, domain.Medium)
	w.exec("UPDATE defense_incidents SET opened_at = now() - interval '300 days'")
	w.exec("UPDATE defense_incidents SET closed_at = now() - interval '179 days 23 hours', close_reason = 'quiet' WHERE id = $1", kept.ID)
	w.exec("UPDATE defense_incidents SET closed_at = now() - interval '180 days 1 hour', close_reason = 'quiet' WHERE id = $1", gone.ID)
	w.must(w.Purge(t.Context()))
	rows, err := w.Pool.Query(t.Context(), "SELECT id::text FROM defense_incidents")
	w.must(err)
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	w.must(err)
	slices.Sort(left)
	want := []string{kept.ID, open.ID}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Fatalf("left %v, want the younger %s and the open %s", left, kept.ID, open.ID)
	}
}

// B-BR-DEF-12: no column can hold an address or an account.
func TestSchemaHasNoPlaceForPersonalData(t *testing.T) {
	w := newWorld(t)
	rows, err := w.Pool.Query(t.Context(), "SELECT table_name || '.' || column_name || ' ' || data_type FROM information_schema.columns WHERE table_name LIKE 'defense%'")
	w.must(err)
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	w.must(err)
	if len(columns) < 40 {
		t.Fatalf("%d columns", len(columns))
	}
	for _, column := range columns {
		for _, word := range []string{"ip", "addr", "account", "user", "agent", "email", "device", "inet", "path", "query"} {
			for part := range strings.FieldsFuncSeq(column, func(r rune) bool { return r == '_' || r == '.' || r == ' ' }) {
				if part == word {
					t.Errorf("column %s", column)
				}
			}
		}
	}
}
