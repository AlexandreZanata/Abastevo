//go:build integration

package adapters

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func block(t *testing.T, pool *pgxpool.Pool, observation, contributor string) {
	t.Helper()
	execute(t, pool, "UPDATE community_observations SET contributor_ref=$2 WHERE id=$1", observation, contributor)
	execute(t, pool, "INSERT INTO trust_current(contributor_ref,tier) VALUES($1,'BLOCKED') ON CONFLICT DO NOTHING", contributor)
}

// B-BR-PR31: what a blocked contributor reported was never the previous price.
func TestBlockedReportsAreNoBaseline(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	fake := insertCommunityPrice(t, pool, station, "ETHANOL", "L", 9990, "STANDARD", now.Add(-31*time.Hour), true)
	block(t, pool, fake, "blocked")
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
	if got := evaluateFresh(t, store, owner, station, now, dropOf("community", "STANDARD", 500, 24)); got != 0 {
		t.Fatalf("drop against a blocked report: %d", got)
	}
}

// B-BR-PR33: nor do their reports keep a price current.
func TestBlockedReportsDoNotKeepAPriceCurrent(t *testing.T) {
	pool := freshDB(t)
	owner, station := newAccount(t, pool), newStation(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	hour := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	rule := saveRule(t, store, owner, 0, []string{station}, threshold("community", "STANDARD", 6200))
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(0), true)
	pass(t, store, owner, rule, hour(0))
	for _, h := range []int{40, 80} {
		block(t, pool, insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(h), true), "blocked")
	}
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", hour(120), true)
	pass(t, store, owner, rule, hour(120))
	if got := deliveredCount(t, store, rule); got != 2 {
		t.Fatalf("delivered %d", got)
	}
}
