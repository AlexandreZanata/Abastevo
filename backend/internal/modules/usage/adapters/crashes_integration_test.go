//go:build integration

package adapters

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"sync"
	"testing"
)

func TestCrashConcurrentCountsAndRetention(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	c := domain.Crash{Version: "3.1.96", Android: 35, Model: "Test", Screen: "map", Frames: []string{"app.Map.open:11"}}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if err := e.store.RecordCrash(ctx, c); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	e.exec(t, `INSERT INTO android_crash_counts SELECT day-90, signature, report, 42 FROM android_crash_counts`)
	e.exec(t, `INSERT INTO android_crash_counts SELECT day-89, signature, report, 5 FROM android_crash_counts WHERE occurrences=12`)
	groups, err := e.store.CrashGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].Count != 17 || groups[0].Report.Screen != "map" {
		t.Fatalf("groups=%v err=%v", groups, err)
	}
	for _, want := range []int64{1, 0} {
		if got, err := e.store.PurgeCrashes(ctx, 10); err != nil || got != want {
			t.Fatalf("purged=%d err=%v", got, err)
		}
	}
	c.Frames = []string{"input@example.invalid"}
	if e.store.RecordCrash(ctx, c) == nil {
		t.Fatal("invalid report accepted")
	}
}
