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

func runKilledRefresh(t *testing.T, handler Refresh) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("the refresh finished before the kill")
		}
	}()
	_ = runRefresh(t, handler)
}

// Every later run failed with "state unavailable" until a person repaired it.
func TestRefreshRecoversFromAKillAfterThePointerMoved(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	first := refreshCurrent(t, portalRoot)
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", "")
	dying := handler
	dying.Promote = func(opts portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
		opts.Now = func() time.Time { panic("killed") }
		return portalgen.Promote(opts)
	}
	runKilledRefresh(t, dying)
	// An operator command may hold the release lock right then.
	lock, err := os.OpenFile(filepath.Join(portalRoot, ".promote.lock"), os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, postponed := platformjobs.Postponed(runRefresh(t, handler)); !postponed {
		t.Fatal("a busy release lock used up an attempt")
	}
	_ = lock.Close()
	counting, generations := countGenerations(handler)
	if err := runRefresh(t, counting); err != nil {
		t.Fatalf("refresh after a kill: %v", err)
	}
	if *generations != 0 {
		t.Fatalf("%d generations for a release that is already live", *generations)
	}
	current, state, err := portalgen.CurrentRelease(portalRoot, "https://portal.example", false)
	if err != nil {
		t.Fatal(err)
	}
	if current.ContentSHA256 == first.ContentSHA256 || state.Previous != first.ContentSHA256 ||
		current.ExportContentSHA256 != "sha256:"+strings.Repeat("b", 64) || current.ServingKey == "" {
		t.Fatalf("release after the recovery = %+v, previous %s", current, state.Previous)
	}
}

func TestRefreshKeepsARevocationAcrossAKill(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialA)
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	official := refreshCurrent(t, portalRoot)
	withdrawn := handler
	withdrawn.Status = func(context.Context) (SourceStatus, error) {
		return SourceStatus{RevisionID: refreshOfficialA, Status: "withdrawn"}, nil
	}
	dying := withdrawn
	dying.Withdraw = func(opts portalgen.WithdrawOptions) (portalgen.ReleaseState, error) {
		readings := 0
		opts.Now = func() time.Time {
			if readings++; readings == 2 {
				panic("killed")
			}
			return time.Now()
		}
		return portalgen.Withdraw(opts)
	}
	runKilledRefresh(t, dying)
	if err := runRefresh(t, withdrawn); err != nil {
		t.Fatalf("refresh after a kill: %v", err)
	}
	state, _ := portalgen.LoadReleaseState(portalRoot)
	if len(state.RevokedOfficial) != 1 || state.RevokedOfficial[0].RevisionID != refreshOfficialA {
		t.Fatalf("revocations = %+v", state.RevokedOfficial)
	}
	// The source publishes the same revision again: it stays refused.
	if err := runRefresh(t, handler); !errors.Is(err, portalgen.ErrOfficialRevoked) && !errors.Is(err, portalgen.ErrReleaseWithdrawn) {
		t.Fatalf("revoked release %s came back: %v", official.ContentSHA256, err)
	}
}
