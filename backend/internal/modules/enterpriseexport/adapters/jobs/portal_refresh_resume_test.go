package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// countGenerations makes the handler count its real generations.
func countGenerations(handler Refresh) (Refresh, *int) {
	n := 0
	handler.Generate = func(opts portalgen.Options) (portalgen.Result, error) {
		n++
		return portalgen.Generate(opts)
	}
	return handler, &n
}

func candidateNames(t *testing.T, portalRoot string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(portalRoot, refreshCandidates))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// The release itself says which inputs it was built from. A lost, old or
// "failed" receipt must not rebuild 180,000 files that are already live.
func TestRefreshRecognisesTheLiveRelease(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialA)
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(portalRoot, refreshStateFile)
	oldReceipt, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialA)
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	live := refreshCurrent(t, portalRoot)
	for name, damage := range map[string]func(){
		"killed before the receipt": func() { _ = os.WriteFile(receipt, oldReceipt, 0o600) },
		"receipt lost":              func() { _ = os.Remove(receipt) },
		"short database error": func() {
			failing := handler
			failing.Status = func(context.Context) (SourceStatus, error) { return SourceStatus{}, errors.New("db blip") }
			if err := runRefresh(t, failing); err == nil {
				t.Fatal("status error accepted")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			damage()
			counting, generations := countGenerations(handler)
			if err := runRefresh(t, counting); err != nil {
				t.Fatal(err)
			}
			if *generations != 0 {
				t.Fatalf("%d generations for a release that is already live", *generations)
			}
			got, _ := loadRefreshState(portalRoot)
			if got.LastOutcome != "noop" || got.LastError != "" || got.PortalContentSHA256 != live.ContentSHA256 || got.GenerationKey == "" {
				t.Fatalf("receipt = %+v", got)
			}
		})
	}
	// Same export content, other official pin: not the same inputs.
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialB)
	counting, generations := countGenerations(handler)
	if err := runRefresh(t, counting); err != nil {
		t.Fatal(err)
	}
	if *generations != 1 || refreshCurrent(t, portalRoot).OfficialRevisionID != refreshOfficialB {
		t.Fatalf("a new official revision did not reach the portal (%d generations)", *generations)
	}
}

// Releases promoted by an older worker carry no inputs. Their receipt still
// counts, and the first run stores the inputs on the release.
func TestRefreshAdoptsAReleaseWithoutInputs(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(portalRoot, portalgen.ReleaseStateFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	for _, release := range state["releases"].([]any) {
		entry := release.(map[string]any)
		if entry["generation_key"] == nil || entry["export_content_sha256"] == nil {
			t.Fatalf("release entry has no inputs: %v", entry)
		}
		delete(entry, "generation_key")
		delete(entry, "export_content_sha256")
	}
	writeRefreshJSON(t, path, state)
	counting, generations := countGenerations(handler)
	for _, step := range []string{"with the receipt", "without the receipt"} {
		if err := runRefresh(t, counting); err != nil {
			t.Fatal(err)
		}
		if *generations != 0 {
			t.Fatalf("%s: %d generations", step, *generations)
		}
		if err := os.Remove(filepath.Join(portalRoot, refreshStateFile)); err != nil {
			t.Fatal(err)
		}
	}
}

// stopWhilePromoting leaves a finished candidate behind, as a deploy during
// the promotion does.
func stopWhilePromoting(t *testing.T, handler Refresh) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	handler.Promote = func(opts portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
		stop()
		return portalgen.Promote(opts)
	}
	if err := handler.Handle(ctx, platformjobs.Job{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped promotion = %v", err)
	}
}

func TestRefreshReusesOnlyAMatchingFinishedCandidate(t *testing.T) {
	sidecar := func(t *testing.T, portalRoot string) string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(portalRoot, refreshCandidates, "portal-*.json"))
		if err != nil || len(found) != 1 {
			t.Fatalf("sidecars = %v %v", found, err)
		}
		return found[0]
	}
	edit := func(field string, value any) func(*testing.T, string, string, *Refresh) {
		return func(t *testing.T, portalRoot, _ string, _ *Refresh) {
			path := sidecar(t, portalRoot)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			if _, ok := doc[field]; !ok {
				t.Fatalf("sidecar has no %s: %s", field, raw)
			}
			doc[field] = value
			writeRefreshJSON(t, path, doc)
		}
	}
	cases := map[string]struct {
		change      func(t *testing.T, portalRoot, exportRoot string, handler *Refresh)
		generations int
	}{
		"unchanged": {func(*testing.T, string, string, *Refresh) {}, 0},
		"newer export": {func(t *testing.T, _, exportRoot string, _ *Refresh) {
			writeRefreshExport(t, exportRoot, "c", "sha256:"+strings.Repeat("c", 64), "7000", refreshOfficialA)
		}, 1},
		"newer official revision": {func(t *testing.T, _, exportRoot string, _ *Refresh) {
			writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialB)
		}, 1},
		"newer generator": {func(t *testing.T, _, _ string, handler *Refresh) {
			handler.LandingURL = "https://landing.example"
		}, 1},
		"content hash of another build": {edit("content_sha256", "sha256:"+strings.Repeat("0", 64)), 1},
		"unknown sidecar version":       {edit("schema_version", "other"), 1},
		"half deleted": {func(t *testing.T, portalRoot, _ string, _ *Refresh) {
			// Removal drops the sidecar first, so a killed one leaves this.
			path := sidecar(t, portalRoot)
			_ = os.Remove(path)
			_ = os.RemoveAll(filepath.Join(strings.TrimSuffix(path, ".json"), "consultar"))
		}, 1},
		"damaged page": {func(t *testing.T, portalRoot, _ string, _ *Refresh) {
			dir := strings.TrimSuffix(sidecar(t, portalRoot), ".json")
			if err := os.WriteFile(filepath.Join(dir, "consultar", "index.html"), []byte("cut"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			exportRoot, portalRoot, handler, _ := refreshFixture(t)
			writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialA)
			if err := runRefresh(t, handler); err != nil {
				t.Fatal(err)
			}
			first := refreshCurrent(t, portalRoot)
			writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialA)
			stopWhilePromoting(t, handler)
			tc.change(t, portalRoot, exportRoot, &handler)
			counting, generations := countGenerations(handler)
			if err := runRefresh(t, counting); err != nil {
				t.Fatal(err)
			}
			if *generations != tc.generations {
				t.Fatalf("generations = %d, want %d", *generations, tc.generations)
			}
			live := refreshCurrent(t, portalRoot) // Verifies every file.
			if live.ContentSHA256 == first.ContentSHA256 {
				t.Fatal("the new export is not live")
			}
			if left := candidateNames(t, portalRoot); len(left) != 0 {
				t.Fatalf("candidates left on disk: %v", left)
			}
		})
	}
}

// An operator command holds the release lock: the finished candidate waits for
// the next run, and the wait costs no attempt.
func TestRefreshKeepsTheCandidateWhileTheReleaseLockIsBusy(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	busy := handler
	busy.Promote = func(portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
		return portalgen.ReleaseState{}, portalgen.ErrReleaseBusy
	}
	err := runRefresh(t, busy)
	if _, postponed := platformjobs.Postponed(err); !errors.Is(err, portalgen.ErrReleaseBusy) || !postponed {
		t.Fatalf("busy release lock = %v, want a postponed job", err)
	}
	counting, generations := countGenerations(handler)
	if err := runRefresh(t, counting); err != nil || *generations != 0 {
		t.Fatalf("next run = %v with %d generations", err, *generations)
	}
	refreshCurrent(t, portalRoot)
}
