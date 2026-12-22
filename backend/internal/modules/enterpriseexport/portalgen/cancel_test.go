package portalgen

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stopAfter is a context that ends after a number of checks, so a test can
// stop a run at an exact file instead of racing a timer.
type stopAfter struct {
	left, checks int
}

func (*stopAfter) Deadline() (time.Time, bool) { return time.Time{}, false }
func (*stopAfter) Done() <-chan struct{}       { return nil }
func (*stopAfter) Value(any) any               { return nil }
func (s *stopAfter) Err() error {
	s.checks++
	if s.checks > s.left {
		return context.Canceled
	}
	return nil
}

const never = 1 << 30

func TestGenerateStopsBetweenFiles(t *testing.T) {
	t.Parallel()
	snapshot := writeFixture(t)
	probe := &stopAfter{left: never}
	result, err := Generate(Options{SnapshotDir: snapshot, OutputDir: filepath.Join(t.TempDir(), "artifact"), Context: probe})
	if err != nil {
		t.Fatal(err)
	}
	if probe.checks < result.Files-1 {
		t.Fatalf("%d checks for %d files", probe.checks, result.Files)
	}
	for _, left := range []int{0, 1, result.Files / 2, result.Files - 2} {
		parent := t.TempDir()
		out := filepath.Join(parent, "artifact")
		if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Context: &stopAfter{left: left}}); !errors.Is(err, context.Canceled) {
			t.Fatalf("stop after %d files = %v", left, err)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("a stopped run published its output")
		}
		// Deleting the partial folder takes minutes on a national portal, so
		// a stopped run leaves it to the next one.
		if left > 1 {
			entries, _ := os.ReadDir(parent)
			if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".artifact.tmp-") {
				t.Fatalf("leftovers = %v", entries)
			}
		}
	}
}

func TestVerifyStopsBetweenFiles(t *testing.T) {
	t.Parallel()
	artifact := releaseCandidate(t, "Posto Alfa")
	probe := &stopAfter{left: never}
	result, err := Verify(artifact, VerifyOptions{SiteURL: "https://portal.example", Context: probe})
	if err != nil {
		t.Fatal(err)
	}
	if probe.checks < result.Files-1 {
		t.Fatalf("%d checks for %d files", probe.checks, result.Files)
	}
	for left := 0; left < probe.checks; left += probe.checks / 9 {
		if _, err := Verify(artifact, VerifyOptions{SiteURL: "https://portal.example", Context: &stopAfter{left: left}}); !errors.Is(err, context.Canceled) {
			t.Fatalf("stop after %d checks = %v", left, err)
		}
	}
}

// Whatever file a shutdown hits, the root stays servable: either the old
// release with its state, or the new one with its state. A later run finishes
// the work and removes the leftovers.
func TestPromoteStoppedAnywhereLeavesAConsistentRoot(t *testing.T) {
	t.Parallel()
	artifacts := []string{releaseCandidate(t, "Posto Alfa"), releaseCandidate(t, "Posto Bravo"), releaseCandidate(t, "Posto Charlie")}
	prepare := func() string {
		root := releaseRoot(t)
		promoteFixture(t, artifacts[0], root)
		promoteFixture(t, artifacts[1], root)
		return root
	}
	options := func(root string, ctx context.Context) PromoteOptions {
		return PromoteOptions{ArtifactDir: artifacts[2], RootDir: root, SiteURL: "https://portal.example", Context: ctx}
	}
	probe := &stopAfter{left: never}
	root := prepare()
	old := currentFixture(t, root).ContentSHA256
	done, err := Promote(options(root, probe))
	if err != nil {
		t.Fatal(err)
	}
	stoppedBefore, stoppedAfter := 0, 0
	stops := []int{probe.checks - 2, probe.checks - 1} // The cleanup comes last.
	for left := 0; left < probe.checks; left += probe.checks / 13 {
		stops = append(stops, left)
	}
	for _, left := range stops {
		root := prepare()
		state, err := Promote(options(root, &stopAfter{left: left}))
		got := currentFixture(t, root).ContentSHA256
		switch {
		case errors.Is(err, ErrReleasePrune):
			// The new release is live; only the cleanup is unfinished.
			stoppedAfter++
			if got != done.Current || state.Current != done.Current {
				t.Fatalf("stop after %d: current=%s state=%s", left, got, state.Current)
			}
		case errors.Is(err, context.Canceled):
			stoppedBefore++
			if got != old {
				t.Fatalf("stop after %d switched the release and reported a stop", left)
			}
		default:
			t.Fatalf("stop after %d = %v", left, err)
		}
		if state, err := Promote(options(root, context.Background())); err != nil || state.Current != done.Current {
			t.Fatalf("rerun after a stop = %+v %v", state, err)
		}
		if got, want := releaseDirs(t, root), sortedNames(old, done.Current); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("stop after %d left %v, want %v", left, got, want)
		}
	}
	if stoppedBefore == 0 || stoppedAfter == 0 {
		t.Fatalf("stops before the switch = %d, during the cleanup = %d; want both", stoppedBefore, stoppedAfter)
	}
}

func TestRemoveTreeStopsAndResumes(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(base, "tree")
	for _, dir := range []string{"a/b", "c", "d"} {
		if err := os.MkdirAll(filepath.Join(tree, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tree, dir, "file"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(base, filepath.Join(tree, "link")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveTree(&stopAfter{left: 5}, tree); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped removal = %v", err)
	}
	if _, err := os.Stat(tree); err != nil {
		t.Fatal("the stopped removal finished anyway")
	}
	if err := RemoveTree(context.Background(), tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Fatal("tree survived")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("removal followed a symlink out of the tree")
	}
	if err := RemoveTree(context.Background(), tree); err != nil {
		t.Fatalf("missing tree = %v", err)
	}
}
