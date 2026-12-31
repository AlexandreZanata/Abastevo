//go:build integration

package jobs

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type observedJob chan Job

func (observedJob) Kind() string                            { return "synthetic" }
func (observedJob) Version() int                            { return 1 }
func (o observedJob) Handle(_ context.Context, j Job) error { o <- j; return nil }

func TestIdlePollsAreBounded(t *testing.T) {
	idle := time.Second
	polls := 0
	for elapsed := time.Duration(0); elapsed < time.Minute; {
		polls++
		elapsed += idle
		idle = nextIdle(idle)
	}
	t.Logf("idle polls first minute=%d, steady=%.1f/min", polls, float64(time.Minute)/float64(idle))
	if idle != 8*time.Second || polls != 10 {
		t.Fatal("unsafe idle fallback")
	}
}

// TestIdleMinute measures completed acquisitions on two dedicated pools.
// Both dispatchers see the same empty queue. One has the one-second fallback,
// the other receives the usual startup notification and listens for work.
func TestIdleMinute(t *testing.T) {
	if os.Getenv("ANPFUEL_MEASURE_IDLE") != "1" {
		t.Skip("opt-in wall-clock queue measurement")
	}
	job := make(observedJob, 1)
	active, pool := freshDispatcher(t, map[string]Handler{job.Kind(): job})
	controlPool, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer controlPool.Close()
	baseline := &Dispatcher{Queue: NewQueue(controlPool), WorkerID: "control", Handlers: active.Handlers}
	listener := NewWakeListener([]*Dispatcher{active})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	stopped := make(chan error, 3)
	go func() { listener.Run(ctx); stopped <- nil }()
	go func() { stopped <- active.Run(ctx) }()
	go func() { stopped <- baseline.Run(ctx) }()
	for range 3 {
		if err := <-stopped; err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
	slow, normal := pool.Stat().AcquireCount(), controlPool.Stat().AcquireCount()
	t.Logf("idle acquisitions per minute with listener=%d baseline=%d", slow, normal)
	if slow < 1 || slow > 12 || normal <= 3*slow {
		t.Fatal("idle workers did not bound database polling")
	}
}

func TestWakeAfterCommitAndRecoverMissingNotice(t *testing.T) {
	got := make(observedJob, 2)
	d, pool := freshDispatcher(t, map[string]Handler{got.Kind(): got})
	other := &Dispatcher{Kind: "other", Queue: d.Queue}
	hub := NewWakeListener([]*Dispatcher{d, other})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); hub.Run(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case <-d.wake:
	case <-time.After(5 * time.Second):
		t.Fatal("no listener")
	}
	select {
	case <-other.wake:
	case <-time.After(5 * time.Second):
		t.Fatal("other lane listener missing")
	}
	pressure := NewReadPressure()
	sent := make(chan struct{})
	go func() { defer close(sent); pressure.Run(ctx, pool) }()
	defer func() { cancel(); <-sent }()
	pressure.Busy()
	for i := 0; i < 200 && !d.Queue.APIBusy(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if !d.Queue.APIBusy() {
		t.Fatal("worker missed API pressure")
	}
	for _, commit := range []bool{false, true} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := Enqueue(ctx, tx, got.Kind(), []byte(`{"version":1}`), "key", 2, time.Time{}); err != nil {
			tx.Rollback(ctx)
			t.Fatal(err)
		}
		if !commit {
			if err := tx.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case <-d.wake:
				t.Fatal("woke on rollback")
			case <-time.After(70 * time.Millisecond):
			}
			continue
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify('anpfuel_jobs','unrecognized')`); err != nil {
			t.Fatal(err)
		}
		select {
		case <-d.wake:
			t.Fatal("premature signal")
		case <-time.After(50 * time.Millisecond):
		}
		then := time.Now()
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case <-d.wake:
		case <-time.After(time.Second):
			t.Fatal("no signal")
		}
		if found, err := d.RunOnce(ctx); err != nil || !found {
			t.Fatal(found, err)
		}
		<-got
		t.Logf("commit to completion=%v", time.Since(then))
		select {
		case <-other.wake:
			t.Fatal("woke wrong lane")
		default:
		}
	}
	// Future work intentionally has no wake-up. It must be found by polling.
	if _, err := Enqueue(ctx, pool, got.Kind(), []byte(`{"version":1}`), "fallback", 2, time.Now().Add(300*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	stop := make(chan error, 1)
	go func() { stop <- d.Run(ctx) }()
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("lost job")
	}
	cancel()
	if err := <-stop; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAdmissionWaitDoesNotConsumeAttemptsOrBlockOtherJobs(t *testing.T) {
	got := make(observedJob, 1)
	d, pool := freshDispatcher(t, map[string]Handler{got.Kind(): got})
	d.Admit = func(kind string) (func(), bool) { return nil, false }
	enqueueRaw(t, pool, got.Kind(), `{"version":1}`, "held")
	if found, err := d.RunOnce(t.Context()); !found || err != nil {
		t.Fatal(found, err)
	}
	if state, n := jobStatus(t, pool, "held"); state != "queued" || n != 0 {
		t.Fatal(state, n)
	}
	released := false
	d.Admit = func(string) (func(), bool) { return func() { released = true }, true }
	enqueueRaw(t, pool, got.Kind(), `{"version":1}`, "free")
	if found, err := d.RunOnce(t.Context()); !found || err != nil || !released {
		t.Fatal(found, err, released)
	}
	if state, n := jobStatus(t, pool, "free"); state != "done" || n != 1 {
		t.Fatal(state, n)
	}
}
