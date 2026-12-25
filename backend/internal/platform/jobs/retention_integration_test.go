//go:build integration

package jobs

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestFinishedSchedulesAreRemovedAndNothingElse(t *testing.T) {
	_, pool := freshQueue(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	insert := func(dedupe, status string, age time.Duration) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO job_queue(id,kind,dedupe_key,status,created_at) VALUES (gen_random_uuid(),'k',$1,$2,$3)`, dedupe, status, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	old, recent := 8*24*time.Hour, 6*24*time.Hour
	insert("schedule:a:1", "done", old)
	insert("schedule:a:2", "done", recent)
	insert("schedule:a:3", "dead", old)
	insert("schedule:a:4", "queued", old)
	insert("schedule:a:5", "leased", old)
	insert("validate:business", "done", old)
	insert("rescheduled:x", "done", old)
	if _, err := pool.Exec(ctx, `INSERT INTO job_queue(id,kind,status,created_at) VALUES (gen_random_uuid(),'no-key','done',$1)`, now.Add(-old)); err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(pool, nil)
	s.now = func() time.Time { return now }
	if n, err := s.PurgeFinished(ctx); err != nil || n != 1 {
		t.Fatalf("purged %d err=%v", n, err)
	}
	rows, err := pool.Query(ctx, `SELECT coalesce(dedupe_key,'none') FROM job_queue ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	want := []string{"none", "rescheduled:x", "schedule:a:2", "schedule:a:3", "schedule:a:4", "schedule:a:5", "validate:business"}
	slices.Sort(left)
	if err != nil || !slices.Equal(left, want) {
		t.Fatalf("left %v err=%v", left, err)
	}
	if n, err := s.PurgeFinished(ctx); err != nil || n != 0 {
		t.Fatalf("second pass %d err=%v", n, err)
	}
}

func TestPurgeIsBoundedPerPass(t *testing.T) {
	_, pool := freshQueue(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO job_queue(id,kind,dedupe_key,status,created_at)
		SELECT gen_random_uuid(),'k','schedule:x:'||n,'done',now()-interval '30 days' FROM generate_series(1,$1) n`, finishedScheduleBatch+5); err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(pool, nil)
	for i, want := range []int64{finishedScheduleBatch, 5, 0} {
		if n, err := s.PurgeFinished(ctx); err != nil || n != want {
			t.Fatalf("pass %d removed %d err=%v; want %d", i, n, err, want)
		}
	}
}

// A schedule longer than the retention could enqueue a purged period twice.
func TestScheduleLongerThanRetentionIsRefused(t *testing.T) {
	_, pool := freshQueue(t)
	s := NewScheduler(pool, []Schedule{{Name: "slow", Kind: "k", Interval: finishedScheduleRetention, Enabled: true,
		Build: func(string) map[string]any { return map[string]any{} }}})
	if _, err := s.Tick(context.Background()); err == nil {
		t.Fatal("accepted")
	}
}

func TestRetryingCountsOnlyWaitingJobsOfTheKindFromTheLimitOn(t *testing.T) {
	q, pool := freshQueue(t)
	ctx := context.Background()
	if n, err := q.Retrying(ctx, "k", 3); err != nil || n != 0 {
		t.Fatalf("empty queue: %d %v", n, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO job_queue(id,kind,status,attempts,max_attempts) VALUES
		(gen_random_uuid(),'k','queued',0,24),(gen_random_uuid(),'k','queued',2,24),
		(gen_random_uuid(),'k','queued',3,24),(gen_random_uuid(),'k','queued',23,24),
		(gen_random_uuid(),'k','leased',4,24),(gen_random_uuid(),'k','done',4,24),(gen_random_uuid(),'k','dead',24,24),
		(gen_random_uuid(),'other','queued',9,24)`); err != nil {
		t.Fatal(err)
	}
	if n, err := q.Retrying(ctx, "k", 3); err != nil || n != 2 {
		t.Fatalf("retrying = %d %v; want the two queued jobs with three attempts or more", n, err)
	}
}

func TestBacklogIgnoresFinishedWork(t *testing.T) {
	q, pool := freshQueue(t)
	ctx := context.Background()
	if queued, dead, oldest, err := q.Backlog(ctx); err != nil || queued != 0 || dead != 0 || !oldest.IsZero() {
		t.Fatalf("empty queue: %d %d %v %v", queued, dead, oldest, err)
	}
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO job_queue(id,kind,status,created_at) VALUES
		(gen_random_uuid(),'k','done',$1::timestamptz-interval '1 day'),(gen_random_uuid(),'k','queued',$1),
		(gen_random_uuid(),'k','queued',$1::timestamptz+interval '1 day'),(gen_random_uuid(),'k','dead',$1),(gen_random_uuid(),'k','leased',$1)`, first); err != nil {
		t.Fatal(err)
	}
	if queued, dead, oldest, err := q.Backlog(ctx); err != nil || queued != 2 || dead != 1 || !oldest.Equal(first) {
		t.Fatalf("backlog: %d %d %v %v", queued, dead, oldest, err)
	}
}
