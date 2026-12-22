package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func atHour(hour, minute int) func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 22, hour, minute, 0, 0, time.UTC) }
}

// A template edit in a release rebuilt 182,192 files at any hour, several
// times a day. Only the data of the portal is urgent.
func TestGeneratorOnlyRefreshWaitsForTheQuietHours(t *testing.T) {
	noon := atHour(12, 0)
	for name, tc := range map[string]struct {
		change  func(t *testing.T, exportRoot, portalRoot string, handler *Refresh)
		now     func() time.Time
		outcome string
	}{
		"new generator at noon":  {nil, noon, "deferred"},
		"before the quiet hours": {nil, atHour(1, 59), "deferred"},
		"first quiet minute":     {nil, atHour(2, 0), "released"},
		"last quiet minute":      {nil, atHour(4, 59), "released"},
		"after the quiet hours":  {nil, atHour(5, 0), "deferred"},
		"new export at noon": {func(t *testing.T, exportRoot, _ string, _ *Refresh) {
			writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialA)
		}, noon, "released"},
		"new official revision at noon": {func(t *testing.T, exportRoot, _ string, _ *Refresh) {
			writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialB)
		}, noon, "released"},
		"official source withdrawn at noon": {func(_ *testing.T, _, _ string, handler *Refresh) {
			handler.Status = func(context.Context) (SourceStatus, error) {
				return SourceStatus{RevisionID: refreshOfficialA, Status: "withdrawn"}, nil
			}
		}, noon, "withdrawn"},
		// Search engines must see it now.
		"site option at noon": {func(_ *testing.T, _, _ string, handler *Refresh) { handler.Indexable = true }, noon, "released"},
		// The landing already dropped the files that the live pages load.
		"landing files at noon": {func(t *testing.T, _, portalRoot string, _ *Refresh) {
			editRelease(t, portalRoot, func(entry map[string]any) { entry["serving_key"] = "sha256:other" })
		}, noon, "released"},
		"release from an older worker": {func(t *testing.T, _, portalRoot string, _ *Refresh) {
			editRelease(t, portalRoot, func(entry map[string]any) { delete(entry, "serving_key") })
		}, noon, "released"},
		"requested at noon": {func(t *testing.T, _, portalRoot string, _ *Refresh) {
			if err := portalgen.RequestRefresh(portalRoot); err != nil {
				t.Fatal(err)
			}
		}, noon, "released"},
	} {
		t.Run(name, func(t *testing.T) {
			exportRoot, portalRoot, handler, js := refreshFixture(t)
			handler.QuietHours = PortalQuietHours
			handler.Now = noon // The first release has nothing to wait for.
			writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialA)
			if err := runRefresh(t, handler); err != nil {
				t.Fatal(err)
			}
			first := refreshCurrent(t, portalRoot)
			if err := os.WriteFile(js, []byte("globalThis.__refresh = 2;\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			handler.Now = tc.now
			if tc.change != nil {
				tc.change(t, exportRoot, portalRoot, &handler)
			}
			counting, generations := countGenerations(handler)
			if err := runRefresh(t, counting); err != nil {
				t.Fatal(err)
			}
			receipt, _ := loadRefreshState(portalRoot)
			if receipt.LastOutcome != tc.outcome {
				t.Fatalf("outcome = %q, want %q", receipt.LastOutcome, tc.outcome)
			}
			if released := tc.outcome == "released"; released != (*generations == 1) {
				t.Fatalf("outcome %q with %d generations", tc.outcome, *generations)
			}
			if tc.outcome == "deferred" && refreshCurrent(t, portalRoot).ContentSHA256 != first.ContentSHA256 {
				t.Fatal("a deferred refresh changed the live release")
			}
			if _, err := os.Stat(filepath.Join(portalRoot, portalgen.RefreshRequestFile)); !os.IsNotExist(err) {
				t.Fatal("the request outlived its refresh")
			}
		})
	}
}

func editRelease(t *testing.T, portalRoot string, edit func(entry map[string]any)) {
	t.Helper()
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
		if entry["serving_key"] == nil {
			t.Fatalf("release entry has no serving key: %v", entry)
		}
		edit(entry)
	}
	writeRefreshJSON(t, path, state)
}

// The build is the expensive part. Once it exists, waiting saves nothing.
func TestDeferredRefreshFinishesABuildThatExists(t *testing.T) {
	exportRoot, portalRoot, handler, js := refreshFixture(t)
	handler.QuietHours = PortalQuietHours
	handler.Now = atHour(4, 50)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	first := refreshCurrent(t, portalRoot)
	if err := os.WriteFile(js, []byte("globalThis.__refresh = 2;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stopWhilePromoting(t, handler)
	handler.Now = atHour(5, 10)
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	if refreshCurrent(t, portalRoot).ContentSHA256 == first.ContentSHA256 {
		t.Fatal("a finished build waits for the next night")
	}
}

func TestRefreshRequestSurvivesAFailedRun(t *testing.T) {
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := ensureRefreshRoot(portalRoot); err != nil {
		t.Fatal(err)
	}
	if err := portalgen.RequestRefresh(portalRoot); err != nil {
		t.Fatal(err)
	}
	request := filepath.Join(portalRoot, portalgen.RefreshRequestFile)
	failing := handler
	failing.Generate = func(portalgen.Options) (portalgen.Result, error) { return portalgen.Result{}, errors.New("disk full") }
	if err := failing.Handle(context.Background(), platformjobs.Job{}); err == nil {
		t.Fatal("failure accepted")
	}
	if _, err := os.Stat(request); err != nil {
		t.Fatalf("a failed run dropped the request: %v", err)
	}
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(request); !os.IsNotExist(err) {
		t.Fatal("the request outlived its refresh")
	}
}
