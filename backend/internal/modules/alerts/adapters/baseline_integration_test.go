//go:build integration

package adapters

import (
	"testing"
	"time"
)

// B-BR-PR31: a report that the consensus outvoted was never the price.
func TestOutvotedReportIsNoBaseline(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	for _, hours := range []int{50, 40, 30, 1} {
		insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Duration(hours)*time.Hour), true)
	}
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 7000, "STANDARD", now.Add(-26*time.Hour), true)
	if got := evaluateFresh(t, store, owner, station, now, dropOf("community", "STANDARD", 500, 24)); got != 0 {
		t.Fatalf("false drop: %d", got)
	}
}

// B-BR-PR31: the price is as old as its representative report, not as the
// newest report of another amount.
func TestCommunityPriceIsDatedByItsRepresentative(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6500, "STANDARD", now.Add(-60*time.Hour), true)
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-30*time.Hour), true)
	execute(t, pool, "UPDATE community_current_prices SET anchor_received_at=$1,expires_at=$2", now.Add(-time.Hour), now.Add(47*time.Hour))
	if got := evaluateFresh(t, store, owner, station, now, dropOf("community", "STANDARD", 200, 24)); got != 1 {
		t.Fatalf("candidates %d", got)
	}
}
