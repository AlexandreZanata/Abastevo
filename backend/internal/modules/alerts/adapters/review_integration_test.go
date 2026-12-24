//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
)

func deliveredCount(t *testing.T, store *Store, rule string) (n int) {
	t.Helper()
	if err := store.Pool.QueryRow(context.Background(), "SELECT count(*) FROM alert_inbox WHERE rule_id=$1 AND dispatched_at IS NOT NULL", rule).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// pass evaluates the rule and settles what is due at one instant.
func pass(t *testing.T, store *Store, owner, rule string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.Evaluate(ctx, owner, rule, "", 100, at); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Dispatch(ctx, at, 25); err != nil {
		t.Fatal(err)
	}
}

func saveRule(t *testing.T, store *Store, owner string, cooldownHours int, stations []string, predicates ...predicate) string {
	t.Helper()
	raw := alwaysPayload(t, map[string]any{"station_ids": stations}, predicates...)
	if cooldownHours > 0 {
		raw = withCooldown(t, raw, cooldownHours)
	}
	rule := newid(t)
	if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: rule, Payload: raw}}}); err != nil {
		t.Fatal(err)
	}
	return rule
}

// B-BR-PR33: the inbox item is the price the person sees, not the database row.
func TestCorrectedOfficialRevisionDoesNotRepeatTheAlert(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	week := pgDate(now.AddDate(0, 0, -7)).Time
	officialWeek(t, pool, station, week, 6000, "published", true)
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("official", "STANDARD", 6200))
	pass(t, store, owner, rule, now)
	officialWeek(t, pool, station, week, 6000, "published", true)
	pass(t, store, owner, rule, now.Add(time.Hour))
	if got := deliveredCount(t, store, rule); got != 1 {
		t.Fatalf("delivered %d", got)
	}
	// A correction that changes the amount is news.
	officialWeek(t, pool, station, week, 5900, "published", true)
	pass(t, store, owner, rule, now.Add(2*time.Hour))
	if got := deliveredCount(t, store, rule); got != 2 {
		t.Fatalf("delivered after a new amount %d", got)
	}
}

func TestUnchangedCommunityPriceAlertsOnce(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	at := func(minutes int) time.Time { return now.Add(time.Duration(minutes) * time.Minute) }
	report := func(milli int64, minutes int) {
		insertCommunityPrice(t, pool, station, "ETHANOL", "L", milli, "STANDARD", at(minutes), true)
	}
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	for i := range 4 {
		report(6000, i*20)
		pass(t, store, owner, rule, at(i*20+1))
	}
	if got := deliveredCount(t, store, rule); got != 1 {
		t.Fatalf("four equal reports: delivered %d", got)
	}
	// Switching the rule off and on is no new price.
	for revision, enabled := range []bool{false, true} {
		if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: rule, ExpectedRevision: int64(revision + 1), Enabled: &enabled}}}); err != nil {
			t.Fatal(err)
		}
	}
	pass(t, store, owner, rule, at(70))
	if got := deliveredCount(t, store, rule); got != 1 {
		t.Fatalf("after off and on: delivered %d", got)
	}
	// The price stops matching and comes back: that is a new alert.
	report(7000, 80)
	pass(t, store, owner, rule, at(81))
	report(6000, 90)
	pass(t, store, owner, rule, at(91))
	if got := deliveredCount(t, store, rule); got != 2 {
		t.Fatalf("back after 7.000: delivered %d", got)
	}
	// So is one that expired and was reported again days later.
	report(6000, 90+72*60)
	pass(t, store, owner, rule, at(91+72*60))
	if got := deliveredCount(t, store, rule); got != 3 {
		t.Fatalf("back after expiry: delivered %d", got)
	}
}

// A price that new reports kept current is the same price, however long the
// rule went without looking at it.
func TestPriceKeptCurrentByReportsIsNotNews(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now, true)
	pass(t, store, owner, rule, now)
	for hours := 40; hours <= 120; hours += 40 {
		insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(time.Duration(hours)*time.Hour), true)
	}
	pass(t, store, owner, rule, now.Add(121*time.Hour))
	if got := deliveredCount(t, store, rule); got != 1 {
		t.Fatalf("delivered %d", got)
	}
}

// B-BR-PR33: a match dropped or met during a cooldown is found again.
func TestCooldownDoesNotLoseTheOtherStations(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	stations := []string{newStation(t, pool), newStation(t, pool)}
	store := NewStore(pool)
	now := alertEvaluationTime()
	for i, station := range stations {
		officialWeek(t, pool, station, pgDate(now.AddDate(0, 0, -3-i)).Time, 6000-int64(i)*100, "published", true)
	}
	rule := saveRule(t, store, owner, 24, stations, threshold("official", "STANDARD", 6200))
	for hour := range 49 {
		pass(t, store, owner, rule, now.Add(time.Duration(hour)*time.Hour))
	}
	if got := deliveredCount(t, store, rule); got != 2 {
		t.Fatalf("delivered %d of 2 stations", got)
	}
}

func TestDroppedCandidateReturnsWithThePrice(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	now := alertEvaluationTime()
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	evaluateAt(t, store, owner, rule, now, 1)
	execute(t, pool, "UPDATE community_current_prices SET availability='DISPUTED'")
	dispatchAt(t, store, now, 25, application.DispatchResult{Dropped: 1})
	execute(t, pool, "UPDATE community_current_prices SET availability='AVAILABLE'")
	if _, err := store.Evaluate(ctx, owner, rule, "", 100, now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	dispatchAt(t, store, now.Add(30*time.Minute), 25, application.DispatchResult{Dispatched: 1})
}

// B-BR-PR37: a window shorter than the time between passes is not missed.
func TestShortWindowIsEvaluatedBeforeItOpens(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime() // 13:00 UTC
	rule := scheduledRule(t, store, owner, "13:05", "13:10", 0, pricedStation(t, pool, now))
	if got := scan(t, store, application.RuleCursor{}, now); got.Candidates != 1 {
		t.Fatalf("pass %+v", got)
	}
	dispatchAt(t, store, now, 25, application.DispatchResult{Skipped: 1})
	dispatchAt(t, store, now.Add(5*time.Minute), 25, application.DispatchResult{Dispatched: 1})
	if got := deliveredCount(t, store, rule); got != 1 {
		t.Fatalf("delivered %d", got)
	}
}

// B-BR-PR37: evaluating what is already known takes no row lock.
func TestRepeatEvaluationLocksNothing(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	now := alertEvaluationTime()
	station := pricedStation(t, pool, now)
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	evaluateAt(t, store, owner, rule, now, 1)
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(holder)
	if _, err = holder.Exec(ctx, "SELECT 1 FROM alert_rules FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if got, err := store.Evaluate(bounded, owner, rule, "", 100, now.Add(time.Minute)); err != nil || got.Candidates != 0 {
		t.Fatalf("repeat %+v %v", got, err)
	}
}

func withCooldown(t *testing.T, raw json.RawMessage, hours int) json.RawMessage {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	payload["schedule"].(map[string]any)["cooldown_hours"] = hours
	out, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// B-BR-PR34: only delivered items are listed.
func TestInboxListsOnlyDeliveredItems(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	stations := []string{pricedStation(t, pool, now), pricedStation(t, pool, now), pricedStation(t, pool, now)}
	rule := saveRule(t, store, owner, 24, stations, threshold("community", "STANDARD", 6200))
	evaluateAt(t, store, owner, rule, now, 3)
	dispatchAt(t, store, now, 25, application.DispatchResult{Dispatched: 1, Skipped: 2})
	execute(t, pool, "UPDATE alert_inbox SET status='dropped' WHERE inbox_id=(SELECT inbox_id FROM alert_inbox WHERE status='evaluated' LIMIT 1)")
	// Waiting candidates, however many and however new, take no place.
	execute(t, pool, "INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload,status,created_at) SELECT $1,gen_random_uuid(),$2,'{}','evaluated',$3 FROM generate_series(1,150)", owner, rule, now.Add(time.Hour))
	rows, err := store.ListInbox(context.Background(), owner, 100)
	if err != nil || len(rows) != 1 || rows[0].Status != "dispatched" {
		t.Fatalf("listed %+v %v", rows, err)
	}
}

// B-BR-PR22: the whole rule is checked again at dispatch, baseline included.
func TestHiddenBaselineStopsTheDispatch(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	fake := insertCommunityPrice(t, pool, station, "ETHANOL", "L", 9990, "STANDARD", now.Add(-31*time.Hour), true)
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
	rule := saveRule(t, store, owner, 0, []string{station}, dropOf("community", "STANDARD", 500, 24))
	evaluateAt(t, store, owner, rule, now, 1)
	execute(t, pool, "UPDATE community_observations SET hidden_at=$2 WHERE id=$1", fake, now)
	dispatchAt(t, store, now.Add(time.Minute), 25, application.DispatchResult{Dropped: 1})
}
