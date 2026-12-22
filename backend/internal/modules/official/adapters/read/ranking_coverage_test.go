package read

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func stationsCoverage(n int64) func(context.Context) (rankingCoverage, error) {
	return func(context.Context) (rankingCoverage, error) { return rankingCoverage{sourceStations: n}, nil }
}

// One phone that loses its signal must not cost the readers who joined it.
func TestCoverageLoadOutlivesTheReaderThatStartedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newCoverageCache(4, time.Minute, time.Now)
		var loads atomic.Int64
		load := func(ctx context.Context) (rankingCoverage, error) {
			loads.Add(1)
			select {
			case <-time.After(time.Second):
				return rankingCoverage{sourceStations: 5}, nil
			case <-ctx.Done():
				return rankingCoverage{}, ctx.Err()
			}
		}
		leader, leave := context.WithCancel(context.Background())
		left := make(chan error, 1)
		go func() {
			_, err := cache.get(leader, rankingCoverageKey{revision: "r"}, load)
			left <- err
		}()
		synctest.Wait()
		answers := make(chan int64, 50)
		for range 50 {
			go func() {
				value, err := cache.get(t.Context(), rankingCoverageKey{revision: "r"}, load)
				if err != nil {
					t.Error(err)
				}
				answers <- value.sourceStations
			}()
		}
		synctest.Wait()
		leave()
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Fatalf("the reader that left got %v", err)
		}
		for range 50 {
			if got := <-answers; got != 5 {
				t.Fatalf("follower got %d stations", got)
			}
		}
		if loads.Load() != 1 {
			t.Fatalf("%d loads", loads.Load())
		}
	})
}

func TestCoverageFailureReachesTheWaitersAndIsNotKept(t *testing.T) {
	cache := newCoverageCache(4, time.Minute, time.Now)
	key := rankingCoverageKey{revision: "r"}
	broken := errors.New("database down")
	if _, err := cache.get(t.Context(), key, func(context.Context) (rankingCoverage, error) { return rankingCoverage{}, broken }); !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
	if _, err := cache.get(t.Context(), key, func(context.Context) (rankingCoverage, error) { panic("corrupt row") }); err == nil {
		t.Fatal("a panic answered as an empty coverage")
	}
	value, err := cache.get(t.Context(), key, stationsCoverage(3))
	if err != nil || value.sourceStations != 3 {
		t.Fatalf("after the failures: %+v, %v", value, err)
	}
}

func TestCoverageLoadThatHangsEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newCoverageCache(4, time.Minute, time.Now)
		_, err := cache.get(t.Context(), rankingCoverageKey{}, func(ctx context.Context) (rankingCoverage, error) {
			<-ctx.Done()
			return rankingCoverage{}, ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestCoverageExpiresAndStaysBounded(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := newCoverageCache(3, time.Minute, func() time.Time { return now })
	read := func(week string, stations int64) int64 {
		t.Helper()
		value, err := cache.get(t.Context(), rankingCoverageKey{revision: week}, stationsCoverage(stations))
		if err != nil {
			t.Fatal(err)
		}
		return value.sourceStations
	}
	if read("current", 1) != 1 || read("current", 2) != 1 {
		t.Fatal("a fresh coverage was loaded again")
	}
	now = now.Add(time.Minute)
	if read("current", 2) != 2 {
		t.Fatal("an expired coverage answered")
	}
	// Someone walks the archive while the current week stays in use.
	for week := range int64(20) {
		read("old-"+strconv.FormatInt(week, 10), week)
		if read("current", 9) != 2 {
			t.Fatal("the week in use was dropped")
		}
		if len(cache.entries) > 3 || cache.order.Len() != len(cache.entries) {
			t.Fatalf("%d entries, %d ordered", len(cache.entries), cache.order.Len())
		}
	}
}
