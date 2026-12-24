//go:build integration

package adapters

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	"github.com/jackc/pgx/v5"
)

// scan runs one evaluation run with a budget that does not bind.
func scan(t *testing.T, store *Store, after application.RuleCursor, now time.Time) application.ScanResult {
	t.Helper()
	got, err := store.EvaluateDue(context.Background(), after, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func inboxCount(t *testing.T, store *Store, owner string) (n int) {
	t.Helper()
	if err := store.Pool.QueryRow(context.Background(), "SELECT count(*) FROM alert_inbox WHERE account_id=$1", owner).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestScanWalksEveryEnabledRuleThatCanMatch(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime() // Tuesday 13:00 UTC.
	first, second := newAccount(t, pool), newAccount(t, pool)
	priced := pricedStation(t, pool, now)
	scheduledRule(t, store, first, "00:00", "00:00", 0, priced)
	scheduledRule(t, store, second, "00:00", "00:00", 0, priced)
	scheduledRule(t, store, second, "20:00", "21:00", 0, priced)              // window closed
	scheduledRule(t, store, second, "00:00", "00:00", 0, newStation(t, pool)) // nothing to read
	disabled := scheduledRule(t, store, second, "00:00", "00:00", 0, priced)
	deleted := scheduledRule(t, store, second, "00:00", "00:00", 0, priced)
	off := false
	if _, err := store.Apply(context.Background(), second, application.Batch{Commands: []application.Command{
		{OperationID: newid(t), RuleID: disabled, ExpectedRevision: 1, Enabled: &off},
		{OperationID: newid(t), RuleID: deleted, ExpectedRevision: 1, Delete: true},
	}}); err != nil {
		t.Fatal(err)
	}
	got := scan(t, store, application.RuleCursor{}, now)
	want := application.ScanResult{Read: 4, Skipped: 2, Candidates: 2, Done: true}
	if got != want {
		t.Fatalf("pass %+v want %+v", got, want)
	}
	// The next pass meets the same prices and adds nothing; no job is queued.
	if again := scan(t, store, application.RuleCursor{}, now.Add(time.Minute)); again.Candidates != 0 {
		t.Fatalf("second pass %+v", again)
	}
	var queued int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM job_queue").Scan(&queued); err != nil || queued != 0 {
		t.Fatalf("jobs queued %d %v", queued, err)
	}
}

func TestScanContinuesAfterItsBudget(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime()
	priced := pricedStation(t, pool, now)
	owners := []string{newAccount(t, pool), newAccount(t, pool), newAccount(t, pool)}
	for _, owner := range owners {
		scheduledRule(t, store, owner, "00:00", "00:00", 0, priced)
	}
	cursor, runs, candidates := application.RuleCursor{}, 0, 0
	for {
		got, err := store.EvaluateDue(context.Background(), cursor, now, time.Nanosecond)
		if err != nil || got.Read > 1 {
			t.Fatalf("run %+v %v", got, err)
		}
		runs, candidates, cursor = runs+1, candidates+got.Candidates, got.Next
		if got.Done {
			break
		}
		if runs > 10 {
			t.Fatal("the pass never ends")
		}
	}
	if candidates != 3 || cursor != (application.RuleCursor{}) {
		t.Fatalf("runs %d candidates %d cursor %+v", runs, candidates, cursor)
	}
}

func TestScanSkipsLapsedAccountsAndSurvivesABrokenRule(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime()
	priced := pricedStation(t, pool, now)
	lapsed, broken, paying := newAccount(t, pool), newAccount(t, pool), newAccount(t, pool)
	scheduledRule(t, store, lapsed, "00:00", "00:00", 0, priced)
	scheduledRule(t, store, lapsed, "00:00", "00:00", 0, priced)
	bad := scheduledRule(t, store, broken, "00:00", "00:00", 0, priced)
	scheduledRule(t, store, paying, "00:00", "00:00", 0, priced)
	execute(t, pool, "UPDATE alert_rules SET payload='{\"unknown\":1}' WHERE rule_id=$1", bad)
	checks := 0
	store.Paid = func(_ context.Context, _ pgx.Tx, owner string) error {
		if owner == lapsed {
			checks++
			return ErrNotEntitled
		}
		return nil
	}
	got := scan(t, store, application.RuleCursor{}, now)
	want := application.ScanResult{Read: 4, Candidates: 1, Lapsed: 2, Failed: 1, Done: true}
	if got != want || checks != 1 {
		t.Fatalf("pass %+v want %+v, %d checks", got, want, checks)
	}
	if inboxCount(t, store, lapsed) != 0 || inboxCount(t, store, paying) != 1 {
		t.Fatal("wrong accounts alerted")
	}
}

// B-BR-PR35: the rules of a lapsed account are not read at all, also when they
// would match nothing, and the account is asked about once.
func TestScanNeverReadsTheRulesOfALapsedAccount(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime()
	priced := pricedStation(t, pool, now)
	lapsed := newAccount(t, pool)
	for range 3 {
		saveRule(t, store, lapsed, 0, []string{priced}, threshold("community", "STANDARD", 5000))
	}
	checks := 0
	store.Paid = func(context.Context, pgx.Tx, string) error { t.Error("locking check"); return nil }
	store.Entitled = func(context.Context, pgx.Tx, string) error { checks++; return ErrNotEntitled }
	got := scan(t, store, application.RuleCursor{}, now)
	if want := (application.ScanResult{Read: 3, Lapsed: 3, Done: true}); got != want || checks != 1 {
		t.Fatalf("pass %+v want %+v, %d checks", got, want, checks)
	}
}

// A store that cannot read anything stops the run instead of walking every rule.
func TestScanStopsWhenEveryRuleFails(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	now := alertEvaluationTime()
	priced := pricedStation(t, pool, now)
	for range 12 {
		scheduledRule(t, store, newAccount(t, pool), "00:00", "00:00", 0, priced)
	}
	store.Paid = func(context.Context, pgx.Tx, string) error { return errUnavailable() }
	got, err := store.EvaluateDue(context.Background(), application.RuleCursor{}, now, time.Minute)
	if err == nil || got.Failed != maxConsecutiveFailures || got.Done || got.Next == (application.RuleCursor{}) {
		t.Fatalf("run %+v %v", got, err)
	}
}
