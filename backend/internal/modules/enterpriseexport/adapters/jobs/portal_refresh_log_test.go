package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

type refreshLog struct{ lines []string }

func (l *refreshLog) add(level, code string, args []any) {
	line := level + " " + code
	for _, arg := range args {
		attr := arg.(slog.Attr)
		if attr.Key == "duration_ms" || attr.Key == "rendered" || attr.Key == "reused" {
			line += " " + attr.Key
			continue
		}
		line += fmt.Sprintf(" %s=%s", attr.Key, attr.Value)
	}
	l.lines = append(l.lines, line)
}
func (l *refreshLog) Info(_ context.Context, code, _ string, args ...any) { l.add("info", code, args) }
func (l *refreshLog) Warn(_ context.Context, code, _ string, args ...any) { l.add("warn", code, args) }
func (l *refreshLog) take() []string {
	lines := l.lines
	l.lines = nil
	return lines
}

func phaseLines(phases ...string) (lines []string) {
	for _, phase := range phases {
		lines = append(lines, "info portal.refresh.phase phase="+phase+" duration_ms")
	}
	return lines
}

func TestRefreshLogsItsCauseAndPhases(t *testing.T) {
	exportRoot, portalRoot, handler, js := refreshFixture(t)
	log := &refreshLog{}
	handler.Log = log
	run := func(what string, want ...string) {
		t.Helper()
		if err := runRefresh(t, handler); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := log.take(); !slices.Equal(got, want) {
			t.Fatalf("%s wrote\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	build := func(cause string) []string {
		return slices.Concat([]string{"info portal.refresh.started cause=" + cause + " reuses_build=false"},
			phaseLines("generate"), []string{"info portal.refresh.pages rendered reused"}, phaseLines("verify", "link", "switch", "prune", "cleanup"))
	}
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", refreshOfficialA)
	run("first release", build("no-live-release")...)
	run("nothing new")
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialA)
	run("new export", build("export")...)
	writeRefreshExport(t, exportRoot, "b", "sha256:"+strings.Repeat("b", 64), "6500", refreshOfficialB)
	run("new official revision", build("official")...)
	if err := os.WriteFile(js, []byte("globalThis.__refresh = 2;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("new script", build("design")...)
	handler.Indexable = true
	run("site option", build("serving")...)

	// A run that finds a finished build says so and has no generate phase.
	writeRefreshExport(t, exportRoot, "c", "sha256:"+strings.Repeat("c", 64), "7000", refreshOfficialB)
	stopWhilePromoting(t, handler)
	log.take()
	run("finished build", slices.Concat([]string{"info portal.refresh.started cause=export reuses_build=true"},
		phaseLines("verify", "link", "switch", "prune", "cleanup"))...)

	// The live release and its state were apart.
	path := filepath.Join(portalRoot, portalgen.ReleaseStateFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := portalgen.LoadReleaseState(portalRoot)
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), `"current": "`+state.Current, `"current": "`+state.Previous, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	run("repaired state", "warn portal.refresh.state-repaired")
}

func TestRefreshLogsAFailedCleanup(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	exportRoot, portalRoot, handler, _ := refreshFixture(t)
	log := &refreshLog{}
	handler.Log = log
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	log.take()
	stuck := filepath.Join(portalRoot, "candidates", "portal-20260101T000000Z-0a1b2c3d")
	if err := os.MkdirAll(filepath.Join(stuck, "pages"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	if err := runRefresh(t, handler); err != nil {
		t.Fatal(err)
	}
	got := log.take()
	if len(got) != 1 || !strings.HasPrefix(got[0], "warn portal.refresh.cleanup-failed error=") {
		t.Fatalf("records = %q", got)
	}
}

func TestRefreshLogsNothingForAFailureOfItsOwn(t *testing.T) {
	// The dispatcher writes the end of the job with its error.
	exportRoot, _, handler, _ := refreshFixture(t)
	log := &refreshLog{}
	handler.Log = log
	handler.Generate = func(portalgen.Options) (portalgen.Result, error) { return portalgen.Result{}, errors.New("disk full") }
	writeRefreshExport(t, exportRoot, "a", "sha256:"+strings.Repeat("a", 64), "6000", "")
	if err := runRefresh(t, handler); err == nil {
		t.Fatal("failure accepted")
	}
	want := append([]string{"info portal.refresh.started cause=no-live-release reuses_build=false"}, phaseLines("cleanup")...)
	if got := log.take(); !slices.Equal(got, want) {
		t.Fatalf("records = %q", got)
	}
}
