package read

import (
	"testing"
	"time"
)

func TestNearbyIndexTriesAgainSoonerThanItChecks(t *testing.T) {
	if got := nextNearbyCheck(0); got != nearbyCheckEvery {
		t.Fatalf("a good check is repeated after %v", got)
	}
	// Two checks fit into the life of a copy, so one failure must not end it.
	var waited time.Duration
	for failures := 1; failures <= 100; failures++ {
		wait := nextNearbyCheck(failures)
		if wait <= 0 || wait > nearbyCheckEvery || failures > 1 && wait < nextNearbyCheck(failures-1) {
			t.Fatalf("wait %v after %d failures", wait, failures)
		}
		if failures <= 5 {
			waited += wait
		}
	}
	if waited > 10*time.Second {
		t.Fatalf("five tries take %v", waited)
	}
}

func TestReadersDoNotWaitForeverForTheFirstCopy(t *testing.T) {
	now := time.Now()
	index := NewNearbyIndex(nil)
	index.now, index.started = func() time.Time { return now }, now
	if index.Ready() == nil {
		t.Fatal("a process without a copy takes readers at once")
	}
	now = now.Add(nearbyFirstLoadWait)
	if err := index.Ready(); err != nil {
		t.Fatalf("the database could answer, but nobody is let in: %v", err)
	}
	index = NewNearbyIndex(nil)
	index.now, index.started = func() time.Time { return now }, now
	index.snapshot.Store(&nearbySnapshot{verified: now, stations: &stationGrid{}})
	now = now.Add(time.Hour)
	if err := index.Ready(); err != nil {
		t.Fatalf("a copy that got old closed the process: %v", err)
	}
}
