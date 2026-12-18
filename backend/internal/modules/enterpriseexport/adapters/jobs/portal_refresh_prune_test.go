package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

func portalReleaseFolders(t *testing.T, portalRoot string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(portalRoot, portalgen.ReleaseDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// B-BR-ESP-REL-01: pruning after each promotion keeps the price-only release a
// source withdrawal falls back to, even when it is neither current nor the
// rollback target.
func TestRefreshKeepsTheWithdrawalFallbackThroughPruning(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "price", "sha256:"+strings.Repeat("c", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	priceOnly := refreshCurrent(t, portalRoot)
	for _, step := range []struct{ name, hash, amount, revision string }{
		{"official-a", "d", "6500", refreshOfficialA},
		{"official-b", "e", "6700", refreshOfficialB},
	} {
		revision := step.revision
		writeRefreshExport(t, exportRoot, step.name, "sha256:"+strings.Repeat(step.hash, 64), step.amount, revision)
		handler.Status = func(context.Context) (SourceStatus, error) {
			return SourceStatus{HasPublished: true, RevisionID: revision, Status: "published"}, nil
		}
		if err := runRefresh(t, handler); err != nil {
			t.Fatal(err)
		}
	}
	officialB := refreshCurrent(t, portalRoot)
	if officialB.OfficialRevisionID != refreshOfficialB {
		t.Fatalf("official B release = %+v", officialB)
	}
	if folders := portalReleaseFolders(t, portalRoot); len(folders) != 3 {
		t.Fatalf("folders = %v, want current, previous and the price-only fallback", folders)
	}
	handler.Status = func(context.Context) (SourceStatus, error) {
		return SourceStatus{HasPublished: false, RevisionID: refreshOfficialB, Status: "withdrawn"}, nil
	}
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	if got := refreshCurrent(t, portalRoot); got.ContentSHA256 != priceOnly.ContentSHA256 {
		t.Fatalf("withdrawal fallback = %+v, want price-only %+v", got, priceOnly)
	}
}

func TestRefreshRecordsAFailedCleanupOnTheRelease(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	handler.Promote = func(opts portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
		state, err := portalgen.Promote(opts)
		if err != nil {
			return state, err
		}
		return state, fmt.Errorf("portal release: promotion committed; run portalrelease prune: %w", portalgen.ErrReleasePrune)
	}
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatalf("a live release with a failed cleanup must not fail the job: %v", err)
	}
	current := refreshCurrent(t, portalRoot)
	refresh, _ := loadRefreshState(portalRoot)
	if refresh.LastOutcome != "released" || refresh.PortalContentSHA256 != current.ContentSHA256 || !strings.Contains(refresh.LastError, "portalrelease prune") {
		t.Fatalf("receipt = %+v", refresh)
	}
	// A cleanup error without a committed promotion is still a failure.
	handler.Promote = func(portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
		return portalgen.ReleaseState{}, portalgen.ErrReleasePrune
	}
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", "")
	if err := runRefresh(t, handler); !errors.Is(err, portalgen.ErrReleasePrune) {
		t.Fatalf("uncommitted promotion = %v", err)
	}
	refresh, _ = loadRefreshState(portalRoot)
	if refresh.LastOutcome != "failed" {
		t.Fatalf("receipt = %+v", refresh)
	}
	if got := refreshCurrent(t, portalRoot); got.ContentSHA256 != current.ContentSHA256 {
		t.Fatal("current changed after a failed promotion")
	}
}
