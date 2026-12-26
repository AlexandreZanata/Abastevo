//go:build integration

package adapters

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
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
		if got, oldest, err := e.store.PurgeCrashes(ctx, 10); err != nil || got != want || oldest.IsZero() != (want == 0) {
			t.Fatalf("purged=%d err=%v", got, err)
		}
	}
	c.Frames = []string{"input@example.invalid"}
	if e.store.RecordCrash(ctx, c) == nil {
		t.Fatal("invalid report accepted")
	}
}

func TestCrashSweepDrainsMoreThanOneBatch(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `INSERT INTO android_crash_counts(day, signature, report)
        SELECT (now() AT TIME ZONE 'UTC')::date-91, lpad(to_hex(i),64,'0'), '{}'::jsonb
        FROM generate_series(1, 501) i`)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := e.store.PurgeCrashes(cancelled, 500); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled sweep: %v", err)
	}
	if _, _, err := e.store.PurgeCrashes(t.Context(), 0); err == nil {
		t.Fatal("invalid batch accepted")
	}
	for _, want := range []int64{501, 0} {
		if got, oldest, err := e.store.PurgeCrashes(t.Context(), 500); err != nil || got != want || oldest.IsZero() != (want == 0) {
			t.Fatalf("purged=%d want=%d err=%v", got, want, err)
		}
	}
}
