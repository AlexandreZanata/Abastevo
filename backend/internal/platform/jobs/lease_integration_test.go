//go:build integration

package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// heldJob runs until released or cancelled, like a portal refresh.
type heldJob struct {
	started chan struct{}
	release chan struct{}
	ended   chan error
}

func newHeldJob() heldJob {
	return heldJob{started: make(chan struct{}, 1), release: make(chan struct{}), ended: make(chan error, 1)}
}
func (heldJob) Kind() string { return "held" }
func (heldJob) Version() int { return 1 }
func (h heldJob) Handle(ctx context.Context, _ Job) error {
	h.started <- struct{}{}
	select {
	case <-h.release:
		h.ended <- nil
		return nil
	case <-ctx.Done():
		h.ended <- context.Cause(ctx)
		return ctx.Err()
	}
}

func TestRunningHandlerKeepsItsLease(t *testing.T) {
	held := newHeldJob()
	d, pool := freshDispatcher(t, map[string]Handler{"held": held})
	d.LeaseTTL = 600 * time.Millisecond
	enqueueRaw(t, pool, "held", `{"version":1}`, "long")
	result := make(chan error, 1)
	go func() { _, err := d.RunOnce(context.Background()); result <- err }()
	<-held.started
	time.Sleep(3 * d.LeaseTTL)
	if job, err := d.Queue.Claim(context.Background(), "held", "second-worker", time.Minute); !errors.Is(err, ErrNoJob) {
		t.Fatalf("a running job was claimed again: token %d, %v", job.LeaseToken, err)
	}
	close(held.release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if status, attempts := jobStatus(t, pool, "long"); status != "done" || attempts != 1 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
}

func TestLostLeaseStopsTheHandler(t *testing.T) {
	held := newHeldJob()
	log := &recordedLog{}
	d, pool := freshDispatcher(t, map[string]Handler{"held": held})
	d.LeaseTTL, d.Log = 600*time.Millisecond, log
	enqueueRaw(t, pool, "held", `{"version":1}`, "lost")
	result := make(chan error, 1)
	go func() { _, err := d.RunOnce(context.Background()); result <- err }()
	<-held.started
	if _, err := pool.Exec(context.Background(), `UPDATE job_queue SET lease_token = lease_token + 1, worker_id = 'other', lease_expires_at = now() + interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	select {
	case cause := <-held.ended:
		if !errors.Is(cause, ErrStaleLease) {
			t.Fatalf("handler stopped with %v, want ErrStaleLease", cause)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler kept running without its lease")
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if status, _ := jobStatus(t, pool, "lost"); status != "leased" {
		t.Fatalf("the new owner lost the job: %s", status)
	}
}

func expireLease(t *testing.T, pool *pgxpool.Pool, key string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE job_queue SET lease_expires_at = now() - interval '1 second' WHERE dedupe_key = $1`, key); err != nil {
		t.Fatal(err)
	}
}

// A handler can settle its own records on the last attempt. When the worker
// dies during that attempt, one more run must still let it do so.
func TestLastAttemptLostWithItsWorkerIsSettledOnce(t *testing.T) {
	var runs []int32
	settling := settlingHandler{run: func(job Job) { runs = append(runs, job.Attempts) }}
	d, pool := freshDispatcher(t, map[string]Handler{"settles": settling})
	ctx := context.Background()
	if _, err := Enqueue(ctx, pool, "settles", []byte(`{"version":1}`), "settles", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Queue.Claim(ctx, "settles", "killed", time.Minute); err != nil {
		t.Fatal(err)
	}
	expireLease(t, pool, "settles")
	if found, err := d.RunOnce(ctx); !found || err != nil {
		t.Fatalf("the handler never settled the lost attempt: %v %v", found, err)
	}
	if len(runs) != 1 || runs[0] != 2 {
		t.Fatalf("runs = %v, want one run past the limit", runs)
	}
	if status, _ := jobStatus(t, pool, "settles"); status != "done" {
		t.Fatalf("status = %s", status)
	}
}

type settlingHandler struct{ run func(Job) }

func (settlingHandler) Kind() string { return "settles" }
func (settlingHandler) Version() int { return 1 }
func (h settlingHandler) Handle(_ context.Context, job Job) error {
	h.run(job)
	return nil
}

// A job that kills its worker never reaches Fail, so the claim itself must
// stop repeating it.
func TestExpiredLeaseParksAfterItsRecoveryRun(t *testing.T) {
	d, pool := freshDispatcher(t, nil)
	ctx := context.Background()
	if _, err := Enqueue(ctx, pool, "crasher", []byte(`{"version":1}`), "crasher", 2, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Enqueue(ctx, pool, "neighbour", []byte(`{"version":1}`), "neighbour", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ { // Two attempts and the recovery run.
		if job, err := d.Queue.Claim(ctx, "crasher", "crashing", time.Minute); err != nil || job.Attempts != int32(attempt) {
			t.Fatalf("run %d: %+v %v", attempt, job, err)
		}
		expireLease(t, pool, "crasher")
	}
	// Another lane may not decide for a kind it does not own.
	if _, err := d.Queue.Claim(ctx, "elsewhere", "other-lane", time.Minute); !errors.Is(err, ErrNoJob) {
		t.Fatal(err)
	}
	if status, _ := jobStatus(t, pool, "crasher"); status != "leased" {
		t.Fatalf("a foreign lane parked the job: %s", status)
	}
	if job, err := d.Queue.Claim(ctx, "crasher", "survivor", time.Minute); !errors.Is(err, ErrNoJob) {
		t.Fatalf("a job was claimed after its recovery run: attempts=%d %v", job.Attempts, err)
	}
	var status, reason string
	if err := pool.QueryRow(ctx, `SELECT status, last_error FROM job_queue WHERE dedupe_key='crasher'`).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "dead" || !strings.Contains(reason, "lease expired") {
		t.Fatalf("status=%s reason=%q", status, reason)
	}
	// The parked job does not cost the general lane its next claim.
	if _, err := pool.Exec(ctx, `UPDATE job_queue SET status='leased', attempts=3, lease_expires_at=now()-interval '1 second' WHERE dedupe_key='crasher'`); err != nil {
		t.Fatal(err)
	}
	job, err := d.Queue.Claim(ctx, "", "general", time.Minute)
	if err != nil || job.Kind != "neighbour" {
		t.Fatalf("claim = %+v %v, want the neighbour", job, err)
	}
	if status, _ := jobStatus(t, pool, "crasher"); status != "dead" {
		t.Fatalf("crasher = %s", status)
	}
}

type panickingHandler struct{}

func (panickingHandler) Kind() string { return "panics" }
func (panickingHandler) Version() int { return 1 }
func (panickingHandler) Handle(context.Context, Job) error {
	var decoded []byte
	_ = decoded[3]
	return nil
}

func TestPanicFailsTheJobAndNotTheWorker(t *testing.T) {
	log := &recordedLog{}
	d, pool := freshDispatcher(t, map[string]Handler{"panics": panickingHandler{}})
	d.Log = log
	enqueueRaw(t, pool, "panics", `{"version":1}`, "panics")
	if found, err := d.RunOnce(context.Background()); !found || err != nil {
		t.Fatal(found, err)
	}
	if status, attempts := jobStatus(t, pool, "panics"); status != "dead" || attempts != 1 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
	if log.count("jobs.handler-panic") != 1 {
		t.Fatalf("records = %v", log.codes)
	}
}
