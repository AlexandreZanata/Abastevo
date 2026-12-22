//go:build integration

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

type cancelOnHandle struct {
	cancel   context.CancelFunc
	complete bool
}

func (cancelOnHandle) Kind() string { return "shutdown-test" }
func (cancelOnHandle) Version() int { return 1 }
func (h cancelOnHandle) Handle(ctx context.Context, _ Job) error {
	h.cancel()
	if h.complete {
		return nil
	}
	return ctx.Err()
}

func TestShutdownFinalizesHeldLease(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(map[bool]string{false: "interrupted", true: "completed"}[complete], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h := cancelOnHandle{cancel: cancel, complete: complete}
			d, pool := freshDispatcher(t, map[string]Handler{h.Kind(): h})
			_, err := Enqueue(context.Background(), pool, h.Kind(), []byte(`{"version":1}`), "shutdown", 3, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if found, err := d.RunOnce(ctx); !found || err != nil {
				t.Fatalf("found=%v err=%v", found, err)
			}
			status, attempts := jobStatus(t, pool, "shutdown")
			// A shutdown says nothing about the job: the interrupted attempt is
			// given back, or three deploys during one long job would park it.
			want, wantAttempts := "queued", 0
			if complete {
				want, wantAttempts = "done", 1
			}
			if status != want || attempts != wantAttempts {
				t.Fatalf("status=%s attempts=%d, want %s/%d", status, attempts, want, wantAttempts)
			}
		})
	}
}

type busyHandler struct{ delay time.Duration }

func (busyHandler) Kind() string { return "busy" }
func (busyHandler) Version() int { return 1 }
func (h busyHandler) Handle(context.Context, Job) error {
	return Postpone(errResourceBusy, h.delay)
}

var errResourceBusy = errors.New("another process holds the resource")

func TestPostponedJobKeepsItsAttempts(t *testing.T) {
	d, pool := freshDispatcher(t, map[string]Handler{"busy": busyHandler{}})
	ctx := context.Background()
	if _, err := Enqueue(ctx, pool, "busy", []byte(`{"version":1}`), "busy", 2, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for range 5 { // More claims than the job has attempts.
		if found, err := d.RunOnce(ctx); !found || err != nil {
			t.Fatal(found, err)
		}
	}
	var status, reason string
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT status, attempts, last_error FROM job_queue WHERE dedupe_key='busy'`).Scan(&status, &attempts, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || attempts != 0 || reason != errResourceBusy.Error() {
		t.Fatalf("status=%s attempts=%d reason=%q", status, attempts, reason)
	}
	d.Handlers["busy"] = busyHandler{delay: time.Hour}
	if found, err := d.RunOnce(ctx); !found || err != nil {
		t.Fatal(found, err)
	}
	if found, err := d.RunOnce(ctx); found || err != nil {
		t.Fatalf("a postponed job ran before its delay: %v %v", found, err)
	}
}

func TestPostponeIsFencedByTheLease(t *testing.T) {
	d, pool := freshDispatcher(t, nil)
	ctx := context.Background()
	enqueueRaw(t, pool, "fenced", `{"version":1}`, "fenced")
	job, err := d.Queue.Claim(ctx, "fenced", "holder", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Queue.Postpone(ctx, job.ID, job.LeaseToken+1, 0, "stale"); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("foreign token = %v, want ErrStaleLease", err)
	}
	if status, attempts := jobStatus(t, pool, "fenced"); status != "leased" || attempts != 1 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
}
