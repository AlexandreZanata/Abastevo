//go:build integration

package adapters

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// show moves the public projection to a report already made, as the consensus
// does by itself when the weights of the votes change.
func show(t *testing.T, pool *pgxpool.Pool, observation string) {
	t.Helper()
	execute(t, pool, `UPDATE community_current_prices p SET amount_milli_brl=o.amount_milli_brl,representative_observation_id=o.id,anchor_received_at=o.received_at,expires_at=o.received_at+interval '48 hours'
FROM community_observations o WHERE o.id=$1 AND p.station_id=o.station_id`, observation)
}

func delivered(t *testing.T, store *Store, rule, station string, milli int) (n int) {
	t.Helper()
	if err := store.Pool.QueryRow(context.Background(), "SELECT count(*) FROM alert_inbox WHERE rule_id=$1 AND dispatched_at IS NOT NULL AND payload->>'station_id'=$2 AND (payload->>'milli')::int=$3", rule, station, milli).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// B-BR-PR33: two reports that disagree are news once each, however often the
// public price moves between them.
func TestProjectionThatSwitchesAlertsOncePerReport(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	hour := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	high := insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(0), true)
	pass(t, store, owner, rule, hour(0))
	low := insertCommunityPrice(t, pool, station, "ETHANOL", "L", 5900, "STANDARD", hour(1), true)
	pass(t, store, owner, rule, hour(1))
	for _, step := range []struct {
		hour  int
		shown string
	}{{6, high}, {7, low}, {24, high}, {25, high}, {26, low}} {
		show(t, pool, step.shown)
		pass(t, store, owner, rule, hour(step.hour))
	}
	if got := deliveredCount(t, store, rule); got != 2 {
		t.Fatalf("delivered %d for two reports", got)
	}
	// A new report of an amount that had been replaced is news.
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(30), true)
	pass(t, store, owner, rule, hour(30))
	if got := delivered(t, store, rule, station, 6000); got != 2 {
		t.Fatalf("delivered 6.000 %d times after a new report", got)
	}
}

// B-BR-PR33: a candidate that waits for the cooldown and sees its price change
// and come back is delivered once.
func TestPriceThatReturnsWhileItsCandidateWaitsAlertsOnce(t *testing.T) {
	for name, between := range map[string]int64{"stops matching": 7000, "still matches": 6100} {
		t.Run(name, func(t *testing.T) {
			pool := freshDB(t)
			owner := newAccount(t, pool)
			stations := []string{newStation(t, pool), newStation(t, pool)}
			store := NewStore(pool)
			now := alertEvaluationTime()
			hour := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
			for _, station := range stations {
				insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(0), true)
			}
			rule := saveRule(t, store, owner, 12, stations, threshold("community", "STANDARD", 6200))
			pass(t, store, owner, rule, hour(0))
			waiting := stations[0]
			if delivered(t, store, rule, waiting, 6000) == 1 {
				waiting = stations[1]
			}
			insertCommunityPrice(t, pool, waiting, "ETHANOL", "L", between, "STANDARD", hour(2), true)
			pass(t, store, owner, rule, hour(2))
			insertCommunityPrice(t, pool, waiting, "ETHANOL", "L", 6000, "STANDARD", hour(3), true)
			for _, h := range []int{3, 12, 13, 24, 25, 36} {
				pass(t, store, owner, rule, hour(h))
			}
			if got, other := delivered(t, store, rule, waiting, 6000), delivered(t, store, rule, waiting, int(between)); got != 1 || other != 0 {
				t.Fatalf("delivered %d of 6.000 and %d of the replaced price", got, other)
			}
		})
	}
}

// B-BR-PR33: the same while the candidate waits for its delivery window.
func TestPriceThatReturnsBeforeTheWindowAlertsOnce(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime() // 13:00 UTC
	minute := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	rule := scheduledRule(t, store, owner, "13:50", "23:00", 0, station)
	for i, milli := range []int64{6000, 5900, 6000} {
		insertCommunityPrice(t, pool, station, "ETHANOL", "L", milli, "STANDARD", minute(i*15), true)
		pass(t, store, owner, rule, minute(i*15+1))
	}
	pass(t, store, owner, rule, minute(50))
	pass(t, store, owner, rule, minute(65))
	if got, all := delivered(t, store, rule, station, 6000), deliveredCount(t, store, rule); got != 1 || all != 1 {
		t.Fatalf("delivered %d of 6.000, %d in all", got, all)
	}
}
