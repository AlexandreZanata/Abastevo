package portalgen

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const pruneSite = "https://portal.example"

func releaseDirs(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, ReleaseDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func stateHashes(state ReleaseState) []string {
	var hashes []string
	for _, release := range state.Releases {
		hashes = append(hashes, release.ContentSHA256)
	}
	sort.Strings(hashes)
	return hashes
}

func sortedNames(hashes ...string) []string {
	var names []string
	for _, hash := range hashes {
		names = append(names, releaseName(hash))
	}
	sort.Strings(names)
	return names
}

func sortedHashes(hashes ...string) []string {
	out := append([]string(nil), hashes...)
	sort.Strings(out)
	return out
}

// legacyBacklog builds the layout found on roots promoted before retention:
// three release folders and state entries, current C and previous B. The
// stale A folder is a hardlinked copy taken before C's promotion pruned it.
func legacyBacklog(t *testing.T) (root, a, b, c string) {
	t.Helper()
	root = releaseRoot(t)
	a = promoteFixture(t, releaseCandidate(t, "Posto Legado A"), root).Current
	b = promoteFixture(t, releaseCandidate(t, "Posto Legado B"), root).Current
	before, _ := LoadReleaseState(root)
	stale, _ := findRelease(before, a)
	// Real stale releases own their files: the refresh job deletes the
	// candidate after promotion. Copy, so nothing else links them.
	saved := privateCopy(t, releasePath(root, a))
	c = promoteFixture(t, releaseCandidate(t, "Posto Legado C"), root).Current
	if err := os.Rename(saved, releasePath(root, a)); err != nil {
		t.Fatal(err)
	}
	state, _ := LoadReleaseState(root)
	state.Releases = append([]Release{stale}, state.Releases...)
	if err := writeReleaseState(root, state); err != nil {
		t.Fatal(err)
	}
	return root, a, b, c
}

func TestKeepSetIsCurrentPreviousAndWithdrawalFallback(t *testing.T) {
	t.Parallel()
	priceOnly := Release{ContentSHA256: "sha256:" + strings.Repeat("1", 64)}
	officialA := Release{ContentSHA256: "sha256:" + strings.Repeat("2", 64), OfficialRevisionID: "rev-a", OfficialLeaseID: "lease-a"}
	officialB := Release{ContentSHA256: "sha256:" + strings.Repeat("3", 64), OfficialRevisionID: "rev-b", OfficialLeaseID: "lease-b"}
	officialC := Release{ContentSHA256: "sha256:" + strings.Repeat("4", 64), OfficialRevisionID: "rev-c", OfficialLeaseID: "lease-c"}
	older := Release{ContentSHA256: "sha256:" + strings.Repeat("5", 64)}
	state := ReleaseState{
		SchemaVersion: ReleaseStateSchema,
		Current:       officialC.ContentSHA256,
		Previous:      officialB.ContentSHA256,
		Releases:      []Release{older, priceOnly, officialA, officialB, officialC},
	}
	keep := releasesToKeep(state, state.Current)
	want := map[string]string{
		officialC.ContentSHA256: KeepCurrent,
		officialB.ContentSHA256: KeepPrevious,
		priceOnly.ContentSHA256: KeepWithdrawalFallback,
	}
	if len(keep) != len(want) {
		t.Fatalf("keep = %v, want %v", keep, want)
	}
	for hash, reason := range want {
		if keep[hash] != reason {
			t.Fatalf("keep[%s] = %q, want %q (all %v)", hash, keep[hash], reason, keep)
		}
	}
	if got := WithdrawalFallback(state, state.Current); got != priceOnly.ContentSHA256 {
		t.Fatalf("fallback = %s, want the newest price-only release", got)
	}
	// A withdrawn price-only release is never a fallback.
	state.Releases[1].Withdrawn = true
	if got := WithdrawalFallback(state, state.Current); got != older.ContentSHA256 {
		t.Fatalf("fallback skipping withdrawn = %s", got)
	}
}

func TestPromoteKeepsOnlyServableReleases(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	a := promoteFixture(t, releaseCandidate(t, "Posto Alfa"), root).Current
	b := promoteFixture(t, releaseCandidate(t, "Posto Bravo"), root).Current
	if got := releaseDirs(t, root); len(got) != 2 {
		t.Fatalf("two promotions keep both releases, got %v", got)
	}
	state := promoteFixture(t, releaseCandidate(t, "Posto Charlie"), root)
	c := state.Current
	if state.Previous != b {
		t.Fatalf("previous = %s, want %s", state.Previous, b)
	}
	if got, want := releaseDirs(t, root), sortedNames(b, c); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("release folders = %v, want %v", got, want)
	}
	if got, want := stateHashes(state), sortedHashes(b, c); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("returned state = %v, want %v", got, want)
	}
	if loaded, _ := LoadReleaseState(root); strings.Join(stateHashes(loaded), ",") != strings.Join(stateHashes(state), ",") {
		t.Fatalf("stored state %v differs from returned %v", stateHashes(loaded), stateHashes(state))
	}
	if got := currentFixture(t, root); got.ContentSHA256 != c {
		t.Fatalf("current = %s", got.ContentSHA256)
	}
	// The rollback target survives; the pruned release is gone for good.
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: b, SiteURL: pruneSite}); err != nil {
		t.Fatalf("rollback to previous after prune: %v", err)
	}
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: a, SiteURL: pruneSite}); err == nil {
		t.Fatal("rollback reached a pruned release")
	}
}

func TestPruneDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	root, a, _, _ := legacyBacklog(t)
	releases := filepath.Join(root, ReleaseDir)
	if err := os.MkdirAll(filepath.Join(releases, ".tmp-"+releaseName(a)+"-crash", "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(releases, "operator-notes.txt"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeDirs := releaseDirs(t, root)
	beforeState, err := os.ReadFile(filepath.Join(root, ReleaseStateFile))
	if err != nil {
		t.Fatal(err)
	}
	// A dry run neither waits for nor takes the release lock.
	unlock, err := lockRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	report, err := PruneReleases(PruneOptions{RootDir: root, DryRun: true})
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if !report.DryRun || len(report.Removed) != 2 || report.DroppedStateEntries != 1 {
		t.Fatalf("dry-run report = %+v", report)
	}
	reasons := map[string]string{}
	for _, entry := range report.Removed {
		reasons[entry.Name] = entry.Reason
	}
	if reasons[releaseName(a)] != PruneSuperseded || reasons[".tmp-"+releaseName(a)+"-crash"] != PruneInterrupted {
		t.Fatalf("removal reasons = %v", reasons)
	}
	if len(report.Untouched) != 1 || report.Untouched[0] != "operator-notes.txt" {
		t.Fatalf("untouched = %v", report.Untouched)
	}
	if !report.Measured || report.Total.Files == 0 || report.Total.Bytes == 0 || report.Total.FreedInodes == 0 || report.Total.FreedBytes == 0 {
		t.Fatalf("dry run must measure the stale release: %+v", report.Total)
	}
	// Without measuring, the plan is identical and reads no file.
	quick, err := PruneReleases(PruneOptions{RootDir: root, DryRun: true, SkipMeasure: true})
	if err != nil || quick.Measured || quick.Total != (ReleaseUsage{}) || len(quick.Removed) != len(report.Removed) || quick.DroppedStateEntries != report.DroppedStateEntries {
		t.Fatalf("unmeasured dry run = %+v %v", quick, err)
	}
	for i := range quick.Removed {
		if quick.Removed[i].Name != report.Removed[i].Name || quick.Removed[i].Reason != report.Removed[i].Reason {
			t.Fatalf("unmeasured plan differs: %+v vs %+v", quick.Removed, report.Removed)
		}
	}
	if got := releaseDirs(t, root); strings.Join(got, ",") != strings.Join(beforeDirs, ",") {
		t.Fatalf("dry run changed folders: %v -> %v", beforeDirs, got)
	}
	afterState, _ := os.ReadFile(filepath.Join(root, ReleaseStateFile))
	if !bytes.Equal(beforeState, afterState) {
		t.Fatal("dry run rewrote state.json")
	}
}

func TestPruneRemovesBacklogAndIsIdempotent(t *testing.T) {
	t.Parallel()
	root, a, b, c := legacyBacklog(t)
	releases := filepath.Join(root, ReleaseDir)
	for _, leftover := range []string{".tmp-" + releaseName(a) + "-crash", ".prune-" + releaseName(a) + "-interrupted"} {
		if err := os.MkdirAll(filepath.Join(releases, leftover, "nested"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(releases, "operator-notes.txt"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := PruneReleases(PruneOptions{RootDir: root, SkipMeasure: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.DryRun || report.Measured || len(report.Removed) != 3 || report.DroppedStateEntries != 1 {
		t.Fatalf("report = %+v", report)
	}
	want := append(sortedNames(b, c), "operator-notes.txt")
	sort.Strings(want)
	if got := releaseDirs(t, root); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("folders after prune = %v, want %v", got, want)
	}
	state, _ := LoadReleaseState(root)
	if got := stateHashes(state); strings.Join(got, ",") != strings.Join(sortedHashes(b, c), ",") {
		t.Fatalf("state after prune = %v", got)
	}
	if state.Current != c || state.Previous != b {
		t.Fatalf("prune moved pointers: %+v", state)
	}
	// Serving is intact: pages, retained assets and the rollback target.
	if got := currentFixture(t, root); got.ContentSHA256 != c {
		t.Fatalf("current = %s", got.ContentSHA256)
	}
	again, err := PruneReleases(PruneOptions{RootDir: root})
	if err != nil || len(again.Removed) != 0 || again.DroppedStateEntries != 0 {
		t.Fatalf("second prune = %+v %v", again, err)
	}
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: b, SiteURL: pruneSite}); err != nil {
		t.Fatalf("rollback after prune: %v", err)
	}
}

func TestPruneKeepsWithdrawnTombstones(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	pausedArtifact := releaseCandidate(t, "Posto Pausado")
	legacyArtifact := releaseCandidate(t, "Posto Legado Retirado")
	legacy := promoteFixture(t, legacyArtifact, root).Current
	paused := promoteFixture(t, pausedArtifact, root).Current
	// Pause the current release, falling back to the legacy one.
	if _, err := Withdraw(WithdrawOptions{RootDir: root, Fallback: legacy, SiteURL: pruneSite}); err != nil {
		t.Fatal(err)
	}
	// A withdrawal recorded before reasons existed fails closed forever.
	if _, err := Withdraw(WithdrawOptions{RootDir: root, SiteURL: pruneSite}); err != nil {
		t.Fatal(err)
	}
	state, _ := LoadReleaseState(root)
	for i := range state.Releases {
		if state.Releases[i].ContentSHA256 == legacy {
			state.Releases[i].WithdrawalReason = ""
		}
	}
	if err := writeReleaseState(root, state); err != nil {
		t.Fatal(err)
	}
	current := promoteFixture(t, releaseCandidate(t, "Posto Atual"), root).Current
	next := promoteFixture(t, releaseCandidate(t, "Posto Seguinte"), root)
	if got, want := releaseDirs(t, root), sortedNames(current, next.Current); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("folders = %v, want %v", got, want)
	}
	for _, hash := range []string{legacy, paused} {
		release, ok := findRelease(next, hash)
		if !ok || !release.Withdrawn {
			t.Fatalf("withdrawn tombstone %s dropped: %+v", hash, next.Releases)
		}
	}
	if _, err := Promote(PromoteOptions{ArtifactDir: legacyArtifact, RootDir: root, SiteURL: pruneSite}); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatalf("pruning resurrected a legacy withdrawal: %v", err)
	}
	// An operational pause stays recoverable: the folder is rebuilt from the
	// candidate, not from the pruned copy.
	resumed, err := Promote(PromoteOptions{ArtifactDir: pausedArtifact, RootDir: root, SiteURL: pruneSite})
	if err != nil || resumed.Current != paused {
		t.Fatalf("paused release could not return: %+v %v", resumed, err)
	}
	if got := currentFixture(t, root); got.ContentSHA256 != paused || got.Withdrawn {
		t.Fatalf("resumed current = %+v", got)
	}
}

// B-BR-ESP-REL-01: the release a withdrawal retired stays recorded as the
// previous one, but nothing can serve it, so its folder leaves with the next
// promotion, also when that promotion brings the same content again.
func TestPromotingTheFallbackAgainRemovesTheWithdrawnFolder(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	artifact := releaseCandidate(t, "Posto Alternativa")
	fallback := promoteFixture(t, artifact, root).Current
	withdrawn := promoteFixture(t, releaseCandidate(t, "Posto Retirado"), root).Current
	if _, err := Withdraw(WithdrawOptions{RootDir: root, Fallback: fallback, SiteURL: pruneSite}); err != nil {
		t.Fatal(err)
	}
	again := promoteFixture(t, artifact, root)
	if got := releaseDirs(t, root); again.Current != fallback || strings.Join(got, ",") != releaseName(fallback) {
		t.Fatalf("folders = %v after %s, want only the fallback", got, again.Current)
	}
	if release, ok := findRelease(again, withdrawn); !ok || !release.Withdrawn {
		t.Fatalf("the withdrawn entry was dropped: %+v", again.Releases)
	}
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: withdrawn, SiteURL: pruneSite}); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatalf("rollback to a withdrawn release: %v", err)
	}
	report, err := PruneReleases(PruneOptions{RootDir: root})
	if err != nil || len(report.Removed) != 0 || len(report.Kept) != 1 || report.Kept[0].Reason != KeepCurrent {
		t.Fatalf("a second prune = %+v %v", report, err)
	}
}

func TestPruneRefusesWithoutAConsistentCurrent(t *testing.T) {
	t.Parallel()
	root, a, _, _ := legacyBacklog(t)
	if _, err := Withdraw(WithdrawOptions{RootDir: root, SiteURL: pruneSite}); err != nil {
		t.Fatal(err)
	}
	before := releaseDirs(t, root)
	for _, dryRun := range []bool{true, false} {
		if _, err := PruneReleases(PruneOptions{RootDir: root, DryRun: dryRun}); !errors.Is(err, ErrNoCurrentRelease) {
			t.Fatalf("prune without current (dry=%v) = %v", dryRun, err)
		}
	}
	if got := releaseDirs(t, root); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatal("refused prune removed folders")
	}
	if err := switchCurrent(root, releaseName(a)); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneReleases(PruneOptions{RootDir: root}); !errors.Is(err, ErrReleaseState) {
		t.Fatalf("prune with pointer/state mismatch = %v", err)
	}
	if got := releaseDirs(t, root); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatal("refused prune removed folders")
	}
	if _, err := PruneReleases(PruneOptions{RootDir: filepath.Join(root, "missing")}); err == nil {
		t.Fatal("prune accepted a missing root")
	}
}

func TestPruneWaitsForTheReleaseLock(t *testing.T) {
	t.Parallel()
	root, _, _, _ := legacyBacklog(t)
	unlock, err := lockRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	before := releaseDirs(t, root)
	if _, err := PruneReleases(PruneOptions{RootDir: root}); !errors.Is(err, ErrReleaseBusy) {
		t.Fatalf("prune during a promotion = %v", err)
	}
	if got := releaseDirs(t, root); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatal("busy prune removed folders")
	}
}

func TestPromoteReportsAFailedCleanupAsCommitted(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	root, a, _, _ := legacyBacklog(t)
	locked := filepath.Join(releasePath(root, a), "consultar")
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(path string, _ os.DirEntry, _ error) error { _ = os.Chmod(path, 0o700); return nil })
	})
	d := releaseCandidate(t, "Posto Delta")
	state, err := Promote(PromoteOptions{ArtifactDir: d, RootDir: root, SiteURL: pruneSite})
	if !errors.Is(err, ErrReleasePrune) {
		t.Fatalf("failed cleanup = %v", err)
	}
	if state.Current == "" || currentFixture(t, root).ContentSHA256 != state.Current {
		t.Fatalf("promotion was not committed: %+v", state)
	}
	if _, ok := findRelease(state, a); ok {
		t.Fatal("state still lists the release being removed")
	}
	// The stale release left the release namespace before deletion failed;
	// a later run finishes the cleanup once the cause is fixed.
	var leftover string
	for _, name := range releaseDirs(t, root) {
		if name == releaseName(a) {
			t.Fatal("stale release still addressable by hash")
		}
		if strings.HasPrefix(name, ".prune-") {
			leftover = name
		}
	}
	if leftover == "" {
		t.Fatal("no interrupted prune left to finish")
	}
	if err := os.Chmod(filepath.Join(root, ReleaseDir, leftover, "consultar"), 0o700); err != nil {
		t.Fatal(err)
	}
	report, err := PruneReleases(PruneOptions{RootDir: root})
	if err != nil || len(report.Removed) != 1 || report.Removed[0].Reason != PruneInterrupted {
		t.Fatalf("repair prune = %+v %v", report, err)
	}
}

func TestPruneApplyRunsOnlyAsTheRootOwner(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("the test needs a root owned by another uid")
	}
	info, err := os.Lstat("/")
	if err != nil {
		t.Fatal(err)
	}
	if err := requireRootOwner("/", info); err == nil || !strings.Contains(err.Error(), "release root owner") {
		t.Fatalf("foreign-owned root accepted: %v", err)
	}
	root := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Posto Dono"), root)
	info, err = os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireRootOwner(root, info); err != nil {
		t.Fatalf("own root refused: %v", err)
	}
}

func TestPruneInBatchesKeepsStateConsistent(t *testing.T) {
	t.Parallel()
	root, a, b, c := legacyBacklog(t)
	leftover := ".tmp-" + releaseName(a) + "-crash"
	if err := os.MkdirAll(filepath.Join(root, ReleaseDir, leftover), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneReleases(PruneOptions{RootDir: root, MaxReleases: -1}); err == nil {
		t.Fatal("negative batch accepted")
	}
	// Oldest first: the leftover has no promotion time, so it goes first and
	// the stale release, its folder and its state entry wait for the next run.
	first, err := PruneReleases(PruneOptions{RootDir: root, MaxReleases: 1})
	if err != nil || len(first.Removed) != 1 || first.Removed[0].Name != leftover || first.Deferred != 1 || first.DroppedStateEntries != 0 {
		t.Fatalf("first batch = %+v %v", first, err)
	}
	state, _ := LoadReleaseState(root)
	if _, ok := findRelease(state, a); !ok {
		t.Fatal("deferred release lost its state entry")
	}
	if got, want := releaseDirs(t, root), sortedNames(a, b, c); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("folders after first batch = %v, want %v", got, want)
	}
	second, err := PruneReleases(PruneOptions{RootDir: root, MaxReleases: 1})
	if err != nil || len(second.Removed) != 1 || second.Removed[0].Name != releaseName(a) || second.Deferred != 0 || second.DroppedStateEntries != 1 {
		t.Fatalf("second batch = %+v %v", second, err)
	}
	state, _ = LoadReleaseState(root)
	if got := stateHashes(state); strings.Join(got, ",") != strings.Join(sortedHashes(b, c), ",") {
		t.Fatalf("state after batches = %v", got)
	}
	if got := currentFixture(t, root); got.ContentSHA256 != c {
		t.Fatalf("current = %s", got.ContentSHA256)
	}
}
