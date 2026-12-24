//go:build integration

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type funcHandler struct {
	kind   string
	handle func(context.Context) error
}

func (h funcHandler) Kind() string                                         { return h.kind }
func (funcHandler) Version() int                                           { return 1 }
func (h funcHandler) Handle(ctx context.Context, _ platformjobs.Job) error { return h.handle(ctx) }

// A long job holds the general lane. A photo queued behind it is checked at
// once, and the general lane keeps its own work waiting, one job at a time.
func TestAPhotoCheckDoesNotWaitForALongGeneralJob(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	started, finish, checked := make(chan struct{}), make(chan struct{}), make(chan struct{})
	handlers := map[string]platformjobs.Handler{
		"long-import": funcHandler{kind: "long-import", handle: func(ctx context.Context) error {
			close(started)
			select {
			case <-finish:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}},
		"verify-evidence": funcHandler{kind: "verify-evidence", handle: func(context.Context) error {
			close(checked)
			return nil
		}},
	}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	dispatchers, err := workerDispatchers(platformjobs.NewQueue(pool), handlers)
	if err != nil {
		t.Fatal(err)
	}
	enqueue := func(kind, dedupe string) {
		t.Helper()
		if _, err := platformjobs.Enqueue(ctx, pool, kind, []byte(`{"version":1}`), dedupe, 3, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue("long-import", "import-1")
	runCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- runDispatchers(runCtx, dispatchers) }()
	defer func() {
		close(finish)
		stop()
		if err := <-stopped; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()

	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("the general lane never started the long job")
	}
	// Older than the photo: a lane that took any kind would claim it first.
	enqueue("long-import", "import-2")
	enqueue("verify-evidence", "verify:photo")
	select {
	case <-checked:
	case <-time.After(10 * time.Second):
		t.Fatal("the photo check waited for the general lane")
	}
	var waiting string
	if err := pool.QueryRow(ctx, "SELECT status FROM job_queue WHERE dedupe_key='import-2'").Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if waiting != "queued" {
		t.Fatalf("second general job = %s, want queued", waiting)
	}
}
