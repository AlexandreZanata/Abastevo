//go:build integration

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// A contributor erasure can wait for the account deletion that queued it.
// Neither that wait nor a second erasure may hold the general dispatcher.
func TestBlockedContributorErasureLeavesAccountAndGeneralJobsRunnable(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	started := make(chan struct{}, 2)
	completed := make(chan string, 3)
	handlers := map[string]jobs.Handler{
		"privacy-erasure": funcHandler{kind: "privacy-erasure", handle: func(ctx context.Context) error {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}},
	}
	for _, kind := range []string{"account-erasure-reconcile", "coins-visit", "coins-sweep"} {
		handlers[kind] = funcHandler{kind: kind, handle: func(context.Context) error {
			completed <- kind
			return nil
		}}
	}
	for _, kind := range []string{"evidence-sweep", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox", "verify-evidence"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	ds, err := workerDispatchers(jobs.NewQueue(pool), handlers)
	if err != nil {
		t.Fatal(err)
	}
	enqueue := func(kind, key string) {
		t.Helper()
		if _, err := jobs.Enqueue(ctx, pool, kind, []byte(`{"version":1}`), key, 3, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue("privacy-erasure", "first")
	stopped := make(chan error, 1)
	go func() { stopped <- runDispatchers(ctx, ds) }()
	defer func() {
		cancel()
		if err := <-stopped; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("contributor erasure never started")
	}
	enqueue("privacy-erasure", "second")
	waiting := map[string]bool{"account-erasure-reconcile": true, "coins-visit": true, "coins-sweep": true}
	for kind := range waiting {
		enqueue(kind, kind)
	}
	deadline := time.After(10 * time.Second)
	for len(waiting) > 0 {
		select {
		case kind := <-completed:
			if !waiting[kind] {
				t.Fatalf("duplicate %s", kind)
			}
			delete(waiting, kind)
		case <-started:
			t.Fatal("concurrent contributor erasures")
		case <-deadline:
			t.Fatalf("jobs blocked behind contributor erasure: %v", waiting)
		}
	}
	var pending int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM job_queue WHERE kind='privacy-erasure' AND dedupe_key='second' AND status='queued'").Scan(&pending); err != nil || pending != 1 {
		t.Fatal("the second erasure must remain queued", pending, err)
	}
}

// The reconciler already erases the contributor synchronously. Its durable
// fallback must survive a crash without competing with the first attempt.
func TestAccountErasureKeepsItsBackupUntilTheRepairDeadline(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	q := jobs.NewQueue(pool)
	ctx := t.Context()
	deadline := time.Now().Add(time.Minute).Truncate(time.Microsecond)
	repair, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	const kind = "privacy-erasure"
	const followup = "community-consensus"
	err := pgx.BeginFunc(repair, pool, func(tx pgx.Tx) error {
		for _, k := range []string{kind, followup} {
			if err := enqueueAccountErasureJob(repair, tx, k, []byte(`{"version":1}`), "test-"+k); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cancel() // The repair stopped without recording completion.
	if _, err := q.Claim(ctx, followup, "general", time.Minute); err != nil {
		t.Fatal("unrelated work was delayed", err)
	}
	if _, err := q.Claim(ctx, kind, "backup", time.Minute); !errors.Is(err, jobs.ErrNoJob) {
		t.Fatal("fallback could compete with the synchronous repair", err)
	}
	// Move only the correctly scheduled backup past its due time.
	tag, err := pool.Exec(ctx, "UPDATE job_queue SET not_before=now() WHERE kind=$1 AND not_before=$2 AND status='queued' AND attempts=0", kind, deadline)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("missing or incorrectly scheduled backup", err)
	}
	job, err := q.Claim(ctx, kind, "backup", time.Minute)
	if err != nil || job.DedupeKey != "test-"+kind || job.Attempts != 1 || job.MaxAttempts != 5 {
		t.Fatal("the original backup must remain recoverable", err)
	}
}
