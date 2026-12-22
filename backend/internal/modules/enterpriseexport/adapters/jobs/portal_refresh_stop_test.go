package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// A deploy gives the worker 60 seconds. A refresh that ignores the shutdown is
// killed at an arbitrary file, still holds its lease, and used to leave a
// "failed" receipt that forced a full regeneration.
func TestRefreshStopsWithTheWorker(t *testing.T) {
	for name, stopping := range map[string]func(h *Refresh, stop context.CancelFunc){
		"while generating": func(h *Refresh, stop context.CancelFunc) {
			h.Generate = func(opts portalgen.Options) (portalgen.Result, error) {
				stop()
				return portalgen.Generate(opts)
			}
		},
		"while promoting": func(h *Refresh, stop context.CancelFunc) {
			h.Promote = func(opts portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
				stop()
				return portalgen.Promote(opts)
			}
		},
		"while reading the source status": func(h *Refresh, stop context.CancelFunc) {
			h.Status = func(ctx context.Context) (SourceStatus, error) {
				stop()
				return SourceStatus{}, ctx.Err()
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			exportRoot, portalRoot, handler, _ := refreshFixture(t)
			writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
			if err := runRefresh(t, handler); err != nil {
				t.Fatal(err)
			}
			first := refreshCurrent(t, portalRoot)
			receipt, _ := loadRefreshState(portalRoot)
			writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", "")
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			stopped := handler
			stopping(&stopped, stop)
			if err := stopped.Handle(ctx, platformjobs.Job{}); !errors.Is(err, context.Canceled) {
				t.Fatalf("a stopped refresh returned %v", err)
			}
			if got := refreshCurrent(t, portalRoot); got.ContentSHA256 != first.ContentSHA256 {
				t.Fatal("a stopped refresh changed the live release")
			}
			if got, _ := loadRefreshState(portalRoot); got != receipt {
				t.Fatalf("a shutdown is not an outcome, but the receipt became %+v", got)
			}
			// The lock is free and the next run publishes the export.
			if err := runRefresh(t, handler); err != nil {
				t.Fatal(err)
			}
			if got := refreshCurrent(t, portalRoot); got.ContentSHA256 == first.ContentSHA256 {
				t.Fatal("the next run did not publish the export")
			}
		})
	}
}

func holdRefreshLock(t *testing.T, portalRoot string) (release func()) {
	t.Helper()
	if err := ensureRefreshRoot(portalRoot); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(portalRoot, refreshLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	return func() { _ = file.Close() }
}

// During a rollout the old worker still holds the lock while the new one
// already claims the job. That must cost seconds, not the job's attempts.
func TestRefreshWaitsForTheOldWorker(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	release := holdRefreshLock(t, portalRoot)
	handler.LockWait = 30 * time.Second
	time.AfterFunc(100*time.Millisecond, release)
	if err := runRefresh(t, handler); err != nil {
		t.Fatalf("refresh while the old worker drains = %v", err)
	}
	refreshCurrent(t, portalRoot)

	// The wait ends with the worker.
	defer holdRefreshLock(t, portalRoot)()
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, stop)
	started := time.Now()
	if err := handler.Handle(ctx, platformjobs.Job{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped wait = %v", err)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Fatalf("the wait ignored the shutdown for %s", waited)
	}
}
