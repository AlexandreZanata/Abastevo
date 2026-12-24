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
					if _, err := store.Dispatch(context.Background(), at, 25); err != nil {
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
