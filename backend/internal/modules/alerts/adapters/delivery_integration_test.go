//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// scheduledRule saves a rule of the stations with a UTC delivery window and a
// cooldown; every day of the week is allowed.
func scheduledRule(t *testing.T, store *Store, owner, start, end string, cooldownHours int, stations ...string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"predicates": []any{threshold("community", "STANDARD", 6200)}, "operator": "AND",
		"target": map[string]any{"station_ids": stations},
		"schedule": map[string]any{"days": []int{0, 1, 2, 3, 4, 5, 6}, "window_start": start, "window_end": end,
			"timezone": "UTC", "quiet_start": "00:00", "quiet_end": "00:00", "cooldown_hours": cooldownHours},
	})
	ruleID := newid(t)
	if _, err := store.Apply(context.Background(), owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, Payload: raw}}}); err != nil {
		t.Fatal(err)
	}
	return ruleID
}

func evaluateAt(t *testing.T, store *Store, owner, ruleID string, now time.Time, want int) {
	t.Helper()
	got, err := store.Evaluate(context.Background(), owner, ruleID, "", 100, now)
	if err != nil || got.Candidates != want {
		t.Fatalf("evaluate %+v %v, want %d", got, err, want)
	}
}

func dispatchAt(t *testing.T, store *Store, now time.Time, limit int, want application.DispatchResult) {
	t.Helper()
	got, err := store.Dispatch(context.Background(), now, limit)
	if err != nil || got != want {
		t.Fatalf("dispatch at %s: %+v %v, want %+v", now.Format(time.RFC3339), got, err, want)
	}
}

func pricedStation(t *testing.T, pool *pgxpool.Pool, now time.Time) string {
	t.Helper()
	station := newStation(t, pool)
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
	return station
}

func ruleStatus(t *testing.T, pool *pgxpool.Pool, ruleID string) string {
	t.Helper()
	var status string
	if err := pool.QueryRow(context.Background(), "SELECT status FROM alert_inbox WHERE rule_id=$1", ruleID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestCooldownCountsFromDispatch(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	ruleID := scheduledRule(t, store, owner, "00:00", "00:00", 2, pricedStation(t, pool, now), pricedStation(t, pool, now))
	evaluateAt(t, store, owner, ruleID, now, 2)

	// Three hours after creation: the cooldown starts here, not at creation.
	dispatchAt(t, store, now.Add(3*time.Hour), 25, application.DispatchResult{Dispatched: 1, Skipped: 1})
	// A provider send keeps the dispatch time.
	if _, err := pool.Exec(context.Background(), "UPDATE alert_inbox SET status='sent' WHERE status='dispatched'"); err != nil {
		t.Fatal(err)
	}
	dispatchAt(t, store, now.Add(4*time.Hour), 25, application.DispatchResult{})
	dispatchAt(t, store, now.Add(5*time.Hour), 25, application.DispatchResult{Dispatched: 1})
}

func TestCandidateExpiresAfterADay(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	ruleID := scheduledRule(t, store, owner, "00:00", "00:00", 0, pricedStation(t, pool, now))
	evaluateAt(t, store, owner, ruleID, now, 1)

	// The price is still public: only the age of the candidate drops it.
	dispatchAt(t, store, now.Add(24*time.Hour), 25, application.DispatchResult{Dropped: 1})
	if got := ruleStatus(t, pool, ruleID); got != "dropped" {
		t.Fatalf("status %s", got)
	}
}

func TestWaitingCandidateHoldsNothingBack(t *testing.T) {
	pool := freshDB(t)
	blocked, lapsed, open := newAccount(t, pool), newAccount(t, pool), newAccount(t, pool)
	store := NewStore(pool)
	isLapsed := false
	store.Paid = func(_ context.Context, _ pgx.Tx, account string) error {
		if isLapsed && account == lapsed {
			return errors.New("alerts: capability required")
		}
		return nil
	}
	now := alertEvaluationTime() // 13:00 UTC
	station := pricedStation(t, pool, now)
	// Created first: one outside its window from 14:00 on, one of a lapsed account.
	waiting := scheduledRule(t, store, blocked, "13:00", "14:00", 0, station)
	evaluateAt(t, store, blocked, waiting, now, 1)
	paused := scheduledRule(t, store, lapsed, "00:00", "00:00", 0, station)
	evaluateAt(t, store, lapsed, paused, now.Add(time.Second), 1)
	isLapsed = true
	ready := scheduledRule(t, store, open, "00:00", "00:00", 0, station)
	evaluateAt(t, store, open, ready, now.Add(2*time.Second), 1)

	at := now.Add(90 * time.Minute)
	dispatchAt(t, store, at, 1, application.DispatchResult{Skipped: 1})
	dispatchAt(t, store, at, 1, application.DispatchResult{Skipped: 1})
	dispatchAt(t, store, at, 1, application.DispatchResult{Dispatched: 1})
	dispatchAt(t, store, at, 25, application.DispatchResult{})
	if got := ruleStatus(t, pool, ready); got != "dispatched" {
		t.Fatalf("status %s", got)
	}

	// Both are still waiting a day later, when they expire.
	dispatchAt(t, store, now.Add(25*time.Hour), 25, application.DispatchResult{Dropped: 2})
}

func TestSkippedCandidateReturnsWhenItsWindowOpens(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime() // 13:00 UTC
	ruleID := scheduledRule(t, store, owner, "13:00", "14:00", 0, pricedStation(t, pool, now))
	evaluateAt(t, store, owner, ruleID, now, 1)
	if _, err := pool.Exec(context.Background(), "UPDATE community_current_prices SET expires_at=$1", now.Add(40*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Created at 15:00, so it lives until 15:00 tomorrow and sees one more window.
	if _, err := pool.Exec(context.Background(), "UPDATE alert_inbox SET created_at=$1", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	dispatchAt(t, store, now.Add(3*time.Hour), 25, application.DispatchResult{Skipped: 1})
	dispatchAt(t, store, now.Add(24*time.Hour-time.Second), 25, application.DispatchResult{})
	dispatchAt(t, store, now.Add(24*time.Hour), 25, application.DispatchResult{Dispatched: 1})
}

func TestInboxListsNewestFirst(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	station := pricedStation(t, pool, now)
	older := scheduledRule(t, store, owner, "00:00", "00:00", 0, station)
	evaluateAt(t, store, owner, older, now, 1)
	newer := scheduledRule(t, store, owner, "00:00", "00:00", 0, station)
	evaluateAt(t, store, owner, newer, now.Add(time.Minute), 1)
	dispatchAt(t, store, now.Add(time.Minute), 1, application.DispatchResult{Dispatched: 1})
	dispatchAt(t, store, now.Add(2*time.Minute), 1, application.DispatchResult{Dispatched: 1})

	rows, err := store.ListInbox(context.Background(), owner, 1)
	if err != nil || len(rows) != 1 || rows[0].RuleID != newer {
		t.Fatalf("newest first %+v %v", rows, err)
	}
}

func TestConcurrentDispatchersShareOneCooldown(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	ruleID := scheduledRule(t, store, owner, "00:00", "00:00", 2, pricedStation(t, pool, now), pricedStation(t, pool, now))
	evaluateAt(t, store, owner, ruleID, now, 2)

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := store.Dispatch(context.Background(), now, 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var dispatched int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM alert_inbox WHERE dispatched_at IS NOT NULL").Scan(&dispatched); err != nil || dispatched != 1 {
		t.Fatalf("dispatched %d %v", dispatched, err)
	}
}

func TestInboxItemsArePurgedAfterThirtyDaysInBatches(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	age := 30 * 24 * time.Hour
	for _, created := range []time.Time{now.Add(-age - 2*time.Hour), now.Add(-age - time.Hour), now.Add(-age), now.Add(-time.Hour)} {
		if _, err := pool.Exec(context.Background(), "INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload,status,created_at) VALUES($1,$2,$3,'{}','dispatched',$4)", owner, newid(t), newid(t), created); err != nil {
			t.Fatal(err)
		}
	}
	purge := func(wantPurged int64, wantOldest time.Time) {
		t.Helper()
		purged, oldest, err := store.PurgeInbox(context.Background(), now, 2)
		if err != nil || purged != wantPurged || !oldest.Equal(wantOldest) {
			t.Fatalf("purge %d %s %v, want %d %s", purged, oldest, err, wantPurged, wantOldest)
		}
	}
	purge(2, now.Add(-age-2*time.Hour))
	purge(1, now.Add(-age))
	purge(0, time.Time{})
	var left int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM alert_inbox").Scan(&left); err != nil || left != 1 {
		t.Fatalf("left %d %v", left, err)
	}
}
