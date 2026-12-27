//go:build integration

package jobs

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestMinuteSchedulesConvergeAndResumeEachMinute(t *testing.T) {
	_, pool := freshQueue(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 10, 1, 1, 0, time.UTC)
	var schedules []Schedule
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep"} {
		schedules = append(schedules, Schedule{Name: kind + "-every-minute", Kind: kind, Version: 1, Enabled: true, Interval: time.Minute, Build: func(string) map[string]any { return map[string]any{"version": 1} }})
	}
	for minute := 0; minute < 3; minute++ {
		var wg sync.WaitGroup
		for i := 0; i < 12; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s := NewScheduler(pool, schedules) // Separate process/restart view.
				s.now = func() time.Time { return at.Add(time.Duration(minute) * time.Minute) }
				if n, err := s.Tick(ctx); err != nil || n != len(schedules) {
					t.Error(n, err)
				}
			}()
		}
		wg.Wait()
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_queue`).Scan(&count); err != nil || count != (minute+1)*len(schedules) {
			t.Fatalf("minute %d created %d jobs, want %d: %v", minute, count, (minute+1)*len(schedules), err)
		}
	}
	var malformed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE payload->>'version' != '1' OR status != 'queued'`).Scan(&malformed); err != nil || malformed != 0 {
		t.Fatal("invalid schedule payload/state", malformed, err)
	}
}

// A schedule that repeats the same idempotent work adds nothing while one row
// of its kind still waits or runs. A second row only makes the queue look
// stuck.
func TestCoalescedScheduleWaitsForTheLiveJob(t *testing.T) {
	q, pool := freshQueue(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	schedule := Schedule{Name: "refresh", Kind: "refresh", Version: 1, Interval: 15 * time.Minute, Enabled: true, Coalesce: true,
		Build: func(string) map[string]any { return map[string]any{} }}
	other := schedule
	other.Name, other.Kind, other.Coalesce = "plain", "plain", false
	s := NewScheduler(pool, []Schedule{schedule, other})
	tick := func(minutes int) {
		t.Helper()
		s.now = func() time.Time { return at.Add(time.Duration(minutes) * time.Minute) }
		if _, err := s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(kind string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind=$1`, kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tick(0)
	tick(15) // Still queued.
	job, err := q.Claim(ctx, "refresh", "worker", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tick(30) // Running.
	if got := rows("refresh"); got != 1 {
		t.Fatalf("rows while one is live = %d, want 1", got)
	}
	if got := rows("plain"); got != 3 {
		t.Fatalf("a schedule without coalescing has %d rows, want 3", got)
	}
	// Work that a producer enqueues itself is never dropped.
	if result, err := Enqueue(ctx, pool, "refresh", []byte(`{"version":1}`), "after-build", 3, time.Time{}); err != nil || !result.Created {
		t.Fatalf("enqueue while one is live = %+v %v", result, err)
	}
	if err := q.Complete(ctx, job.ID, job.LeaseToken); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE job_queue SET status='done' WHERE dedupe_key='after-build'`); err != nil {
		t.Fatal(err)
	}
	tick(31) // The skipped period is caught up as soon as nothing is live.
	if got := rows("refresh"); got != 3 {
		t.Fatalf("rows after the work ended = %d, want 3", got)
	}
}

// A daily job that needs what the night leaves starts later in the day, once, also
// when the worker was away at that hour.
func TestDailyScheduleWaitsForItsHour(t *testing.T) {
	_, pool := freshQueue(t)
	s := NewScheduler(pool, []Schedule{{
		Name: "check", Kind: "check", Version: 1, Interval: 24 * time.Hour, NotBefore: 11 * time.Hour, Enabled: true,
		Build: func(string) map[string]any { return map[string]any{} },
	}})
	for _, tc := range []struct {
		at   string
		jobs int
	}{
		{"2026-12-24T00:00:00Z", 0},
		{"2026-12-24T10:59:59Z", 0},
		{"2026-12-24T11:00:00Z", 1},
		{"2026-12-24T23:59:59Z", 1},
		{"2026-12-25T07:00:00Z", 1},
		{"2026-12-25T20:00:00-03:00", 2},
		{"2026-12-25T23:00:00-03:00", 2},
	} {
		at, err := time.Parse(time.RFC3339, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return at }
		if _, err := s.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM job_queue`).Scan(&count); err != nil || count != tc.jobs {
			t.Errorf("at %s: %d jobs, want %d (%v)", tc.at, count, tc.jobs, err)
		}
	}
}
