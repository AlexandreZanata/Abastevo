//go:build integration

package adapters

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
)

// B-BR-PR37: a cooldown of a day and a short daily window deliver every day, at
// the opening of the window, with a pass every 15 minutes.
func TestDailyCooldownDoesNotSkipAWindow(t *testing.T) {
	for _, end := range []string{"13:10", "14:05"} {
		t.Run("window to "+end, func(t *testing.T) {
			pool := freshDB(t)
			owner := newAccount(t, pool)
			store := NewStore(pool)
			now := alertEvaluationTime() // 13:00 UTC
			stations := []string{}
			for i := range 6 {
				station := newStation(t, pool)
				// One survey date each: a week has one current revision.
				officialWeek(t, pool, station, pgDate(now.AddDate(0, 0, -2-i)).Time, 6000, "published", true)
				stations = append(stations, station)
			}
			raw := alwaysPayload(t, map[string]any{"station_ids": stations}, threshold("official", "STANDARD", 6200))
			raw = withSchedule(t, raw, map[string]any{"window_start": "13:05", "window_end": end, "cooldown_hours": 24})
			rule := newid(t)
			if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: rule, Payload: raw}}}); err != nil {
				t.Fatal(err)
			}
			for at := now.Add(-time.Hour); at.Before(now.Add(6 * 24 * time.Hour)); at = at.Add(time.Minute) {
				busy := at.Hour() >= 12 && at.Hour() < 15
				if at.Minute()%15 == 0 {
					scan(t, store, application.RuleCursor{}, at)
				}
				if busy || at.Minute()%15 == 0 {
					// The job never runs at exactly the same instant: up to 900 ms late,
					// less on each day, as a run a day later may be.
					late := time.Duration(9-int(at.Sub(now)/(24*time.Hour))) * 100 * time.Millisecond
					if _, err := store.Dispatch(context.Background(), at.Add(late), 25); err != nil {
						t.Fatal(err)
					}
				}
			}
			var days, delivered, late int
			if err := pool.QueryRow(context.Background(), `SELECT count(DISTINCT (dispatched_at AT TIME ZONE 'UTC')::date), count(*),
 count(*) FILTER (WHERE to_char(dispatched_at AT TIME ZONE 'UTC','HH24:MI')<>'13:05') FROM alert_inbox WHERE rule_id=$1 AND dispatched_at IS NOT NULL`, rule).Scan(&days, &delivered, &late); err != nil {
				t.Fatal(err)
			}
			if days != 6 || delivered != 6 || late != 0 {
				t.Fatalf("delivered %d on %d days, %d after the opening", delivered, days, late)
			}
		})
	}
}

// B-BR-PR33: switching a rule off and on does not cost the waiting candidate,
// also when no pass runs before the window opens.
func TestSwitchingOffAndOnKeepsTheWaitingCandidate(t *testing.T) {
	for _, source := range []string{"community", "official"} {
		t.Run(source, func(t *testing.T) {
			pool := freshDB(t)
			owner, station := newAccount(t, pool), newStation(t, pool)
			store := NewStore(pool)
			now := alertEvaluationTime() // 13:00 UTC
			insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
			officialWeek(t, pool, station, pgDate(now.AddDate(0, 0, -2)).Time, 6000, "published", true)
			raw := alwaysPayload(t, map[string]any{"station_ids": []string{station}}, threshold(source, "STANDARD", 6200))
			raw = withSchedule(t, raw, map[string]any{"window_start": "13:40", "window_end": "13:50"})
			rule := newid(t)
			if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: rule, Payload: raw}}}); err != nil {
				t.Fatal(err)
			}
			evaluateAt(t, store, owner, rule, now.Add(5*time.Minute), 1)
			for revision, enabled := range []bool{false, true} {
				if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: rule, ExpectedRevision: int64(revision + 1), Enabled: &enabled}}}); err != nil {
					t.Fatal(err)
				}
			}
			dispatchAt(t, store, now.Add(40*time.Minute), 25, application.DispatchResult{Dispatched: 1})
		})
	}
}

// B-BR-PR33: an item that was never delivered does not return for a report
// that an earlier item of the same amount already delivered.
func TestDeliveredReportDoesNotReturnThroughAnUndeliveredItem(t *testing.T) {
	for name, dropped := range map[string]bool{"dropped item": true, "waiting item": false} {
		t.Run(name, func(t *testing.T) {
			pool := freshDB(t)
			owner := newAccount(t, pool)
			a, b := newStation(t, pool), newStation(t, pool)
			store := NewStore(pool)
			now := alertEvaluationTime()
			hour := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
			report := func(station string, milli int64, h int) string {
				return insertCommunityPrice(t, pool, station, "ETHANOL", "L", milli, "STANDARD", hour(h), true)
			}
			rule := saveRule(t, store, owner, 3, []string{a, b}, threshold("community", "STANDARD", 6200))
			first := report(b, 6000, 0)
			pass(t, store, owner, rule, hour(0))
			report(b, 7000, 7)
			pass(t, store, owner, rule, hour(7))
			report(a, 6000, 8)
			report(b, 6000, 8)
			if _, err := store.Evaluate(context.Background(), owner, rule, "", 100, hour(8)); err != nil {
				t.Fatal(err)
			}
			// Station A is delivered first and the item of B waits.
			execute(t, pool, "UPDATE alert_inbox SET due_at=$2 WHERE status='evaluated' AND payload->>'station_id'=$1", b, hour(8).Add(time.Minute))
			dispatchAt(t, store, hour(8), 1, application.DispatchResult{Dispatched: 1})
			report(b, 7100, 9)
			pass(t, store, owner, rule, hour(9))
			if dropped {
				pass(t, store, owner, rule, hour(11))
			}
			show(t, pool, first)
			for _, h := range []int{15, 16} {
				pass(t, store, owner, rule, hour(h))
			}
			if got := delivered(t, store, rule, b, 6000); got != 1 {
				t.Fatalf("delivered %d of the same report", got)
			}
			report(b, 6000, 20)
			pass(t, store, owner, rule, hour(20))
			if got := delivered(t, store, rule, b, 6000); got != 2 {
				t.Fatalf("delivered %d after a new report", got)
			}
		})
	}
}

// B-BR-PR34: retention does not forget what was said of a price that stands.
func TestRetentionDoesNotRepeatAStandingPrice(t *testing.T) {
	for name, every := range map[string]int{"evaluated daily": 1, "evaluated after five weeks": 35} {
		t.Run(name, func(t *testing.T) {
			pool := freshDB(t)
			owner, station := newAccount(t, pool), newStation(t, pool)
			store := NewStore(pool)
			now := alertEvaluationTime()
			day := func(d int) time.Time { return now.AddDate(0, 0, d) }
			rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
			purge := func(at time.Time) {
				t.Helper()
				if _, _, err := store.PurgeInbox(context.Background(), at, 500); err != nil {
					t.Fatal(err)
				}
			}
			for d := range 71 {
				insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", day(d), true)
				if d%every == 0 {
					pass(t, store, owner, rule, day(d))
				}
				purge(day(d))
				if d == 31 {
					if rows, err := store.ListInbox(context.Background(), owner, 100); err != nil || len(rows) != 0 {
						t.Fatalf("listed after retention %+v %v", rows, err)
					}
				}
			}
			var items, dispatched int
			count := func() {
				t.Helper()
				if err := pool.QueryRow(context.Background(), "SELECT count(*), count(*) FILTER (WHERE dispatched_at>$1) FROM alert_inbox", day(0)).Scan(&items, &dispatched); err != nil {
					t.Fatal(err)
				}
			}
			if count(); items != 1 || dispatched != 0 {
				t.Fatalf("items %d, repeated %d", items, dispatched)
			}
			// Once the price is gone, so is the item.
			purge(day(110))
			if count(); items != 0 {
				t.Fatalf("items %d after the price lapsed", items)
			}
		})
	}
}
