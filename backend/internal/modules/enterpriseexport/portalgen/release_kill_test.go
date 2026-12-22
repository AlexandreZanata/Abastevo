package portalgen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const killSite = "https://portal.example"

// killed runs an operation that dies on the given reading of its clock. All
// three operations read it right after they moved the pointer, so this leaves
// exactly what a SIGKILL there leaves. A dead process frees its flock too.
func killed(t *testing.T, reading int, operation func(now func() time.Time)) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("the operation finished before the kill")
		}
	}()
	operation(func() time.Time {
		if reading--; reading == 0 {
			panic("killed")
		}
		return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	})
}

func recoverRoot(t *testing.T, root string) bool {
	t.Helper()
	repaired, err := Recover(RecoverOptions{RootDir: root, SiteURL: killSite})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Recover(RecoverOptions{RootDir: root, SiteURL: killSite}); again || err != nil {
		t.Fatalf("second recovery = %v %v, want nothing to do", again, err)
	}
	return repaired
}

func TestRecoverAfterAKilledPromotion(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	first := promoteFixture(t, releaseCandidate(t, "Posto A"), root).Current
	candidate := espOfficialArtifact(t, "Posto B")
	content, err := ArtifactContent(candidate)
	if err != nil {
		t.Fatal(err)
	}
	killed(t, 1, func(now func() time.Time) {
		_, _ = Promote(PromoteOptions{ArtifactDir: candidate, RootDir: root, SiteURL: killSite, Now: now})
	})
	if _, _, err := CurrentReleaseHeader(root); !errors.Is(err, ErrReleaseState) {
		t.Fatalf("the kill left %v, want pointer and state apart", err)
	}
	if !recoverRoot(t, root) {
		t.Fatal("nothing was repaired")
	}
	state, _ := LoadReleaseState(root)
	if state.Current != content || state.Previous != first {
		t.Fatalf("current %s previous %s, want %s and %s", state.Current, state.Previous, content, first)
	}
	got := currentFixture(t, root)
	want, err := Verify(candidate, VerifyOptions{SiteURL: killSite})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != want.Pages || got.Files != want.Files || got.Bytes != want.Bytes || got.PromotedAt == "" ||
		got.OfficialRevisionID != "00000000-0000-4000-8000-0000000000f1" || got.OfficialLeaseID == "" ||
		got.OfficialEdition != "2025" || got.OfficialSourceChecksum == "" {
		t.Fatalf("rebuilt entry = %+v, want %+v with its official pin", got, want)
	}
	// The release before it is still the rollback target.
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: first, SiteURL: killSite}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverAfterAKilledRollback(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	first := promoteFixture(t, releaseCandidate(t, "Posto A"), root)
	second := promoteFixture(t, releaseCandidate(t, "Posto B"), root).Current
	entry, _ := findRelease(first, first.Current)
	killed(t, 1, func(now func() time.Time) {
		_, _ = Rollback(RollbackOptions{RootDir: root, Target: first.Current, SiteURL: killSite, Now: now})
	})
	recoverRoot(t, root)
	state, _ := LoadReleaseState(root)
	if state.Current != first.Current || state.Previous != second || len(state.Releases) != 2 {
		t.Fatalf("state after a killed rollback = %+v", state)
	}
	if got := currentFixture(t, root); got != entry {
		t.Fatalf("a known entry was rewritten: %+v, want %+v", got, entry)
	}
}

// A withdrawal is a promise to the source. The marks are on disk before the
// page goes away, so a kill cannot lose them.
func TestRecoverAfterAKilledWithdrawal(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		reason       string
		fallback     bool
		pointerMoved bool
	}{
		"revoked, fallback, pointer moved":       {withdrawalRevoked, true, true},
		"revoked, fallback, pointer still there": {withdrawalRevoked, true, false},
		"revoked, pointer removed":               {withdrawalRevoked, false, true},
		"revoked, pointer still there":           {withdrawalRevoked, false, false},
		"pause, pointer still there":             {withdrawalPause, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := releaseRoot(t)
			fallback := ""
			if tc.fallback {
				fallback = promoteFixture(t, releaseCandidate(t, "Posto sem multas"), root).Current
			}
			official := espOfficialArtifact(t, "Posto com multas")
			withdrawn := promoteFixture(t, official, root).Current
			killed(t, 2, func(now func() time.Time) {
				_, _ = Withdraw(WithdrawOptions{RootDir: root, Fallback: fallback, SiteURL: killSite, Reason: tc.reason, Now: now})
			})
			state, _ := LoadReleaseState(root)
			if entry, _ := findRelease(state, withdrawn); !entry.Withdrawn || entry.WithdrawalReason != tc.reason {
				t.Fatalf("the page left before its mark was stored: %+v", entry)
			}
			if revoked := len(state.RevokedOfficial) == 1; revoked != (tc.reason == withdrawalRevoked) {
				t.Fatalf("revocations on disk = %+v", state.RevokedOfficial)
			}
			if !tc.pointerMoved {
				if err := switchCurrent(root, releaseName(withdrawn)); err != nil {
					t.Fatal(err)
				}
			}
			if !recoverRoot(t, root) {
				t.Fatal("nothing was repaired")
			}
			if current, exists, err := readCurrent(root); err != nil || current != fallback || exists != tc.fallback {
				t.Fatalf("pointer = %q %v %v, want %q", current, exists, err, fallback)
			}
			state, _ = LoadReleaseState(root)
			if state.Current != fallback || state.Previous != withdrawn {
				t.Fatalf("current %q previous %q", state.Current, state.Previous)
			}
			if entry, _ := findRelease(state, withdrawn); !entry.Withdrawn || entry.WithdrawalReason != tc.reason {
				t.Fatalf("the recovery changed the mark: %+v", entry)
			}
			if tc.reason != withdrawalRevoked {
				return
			}
			_, err := Promote(PromoteOptions{ArtifactDir: official, RootDir: root, SiteURL: killSite})
			if !errors.Is(err, ErrReleaseWithdrawn) && !errors.Is(err, ErrOfficialRevoked) {
				t.Fatalf("revoked content was promoted again: %v", err)
			}
		})
	}
}

func TestRecoverRefusesWhatItCannotProve(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		damage func(t *testing.T, root string, state *ReleaseState, content string)
		want   error
	}{
		"official identity revoked": {func(_ *testing.T, _ string, state *ReleaseState, _ string) {
			state.RevokedOfficial = []OfficialRevocation{{
				RevisionID: state.Releases[1].OfficialRevisionID, LeaseID: state.Releases[1].OfficialLeaseID, Reason: withdrawalRevoked,
			}}
			state.Releases = state.Releases[:1]
		}, ErrOfficialRevoked},
		"withdrawn before": {func(_ *testing.T, _ string, state *ReleaseState, _ string) {
			state.Releases[1].Withdrawn, state.Releases[1].WithdrawalReason = true, withdrawalPause
		}, ErrReleaseWithdrawn},
		"manifest damaged": {func(t *testing.T, root string, state *ReleaseState, content string) {
			state.Releases = state.Releases[:1]
			path := filepath.Join(releasePath(root, content), "portal-manifest.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			raw = slices.Concat(raw[:len(raw)/2], []byte("  "), raw[len(raw)/2:])
			if err := os.WriteFile(path, raw[:len(raw)-40], 0o600); err != nil {
				t.Fatal(err)
			}
		}, ErrReleaseState},
		"manifest edited": {func(t *testing.T, root string, state *ReleaseState, content string) {
			state.Releases = state.Releases[:1]
			dir := releasePath(root, content)
			manifest, err := readPortalManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			manifest.OfficialRecords.LeaseID = "another lease"
			raw, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "portal-manifest.json"), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}, ErrReleaseState},
		"folder gone": {func(t *testing.T, root string, state *ReleaseState, content string) {
			state.Releases = state.Releases[:1]
			if err := os.RemoveAll(releasePath(root, content)); err != nil {
				t.Fatal(err)
			}
		}, ErrReleaseState},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := releaseRoot(t)
			first := promoteFixture(t, releaseCandidate(t, "Posto A"), root).Current
			state := promoteFixture(t, espOfficialArtifact(t, "Posto B"), root)
			content := state.Current
			tc.damage(t, root, &state, content)
			state.Current, state.Previous = first, ""
			if err := writeReleaseState(root, state); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(filepath.Join(root, ReleaseStateFile))
			if repaired, err := Recover(RecoverOptions{RootDir: root, SiteURL: killSite}); repaired || !errors.Is(err, tc.want) {
				t.Fatalf("recovery = %v %v, want %v", repaired, err, tc.want)
			}
			if after, _ := os.ReadFile(filepath.Join(root, ReleaseStateFile)); string(after) != string(before) {
				t.Fatal("a refused recovery wrote the state")
			}
		})
	}
}

// Without the entry a withdrawal had nothing to mark and lost the revocation.
func TestWithdrawAfterAKilledPromotionStoresTheRevocation(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Posto A"), root)
	candidate := espOfficialArtifact(t, "Posto B")
	killed(t, 1, func(now func() time.Time) {
		_, _ = Promote(PromoteOptions{ArtifactDir: candidate, RootDir: root, SiteURL: killSite, Now: now})
	})
	state, err := Withdraw(WithdrawOptions{RootDir: root, SiteURL: killSite, Reason: withdrawalRevoked})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.RevokedOfficial) != 1 {
		t.Fatalf("the withdrawal recorded no revocation: %+v", state)
	}
}

// The release that was live must stay a rollback target of the next one.
func TestPromoteAfterAKilledPromotionKeepsTheRollbackTarget(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Posto A"), root)
	candidate := releaseCandidate(t, "Posto B")
	content, err := ArtifactContent(candidate)
	if err != nil {
		t.Fatal(err)
	}
	killed(t, 1, func(now func() time.Time) {
		_, _ = Promote(PromoteOptions{ArtifactDir: candidate, RootDir: root, SiteURL: killSite, Now: now})
	})
	promoteFixture(t, releaseCandidate(t, "Posto C"), root)
	if _, err := Rollback(RollbackOptions{RootDir: root, Target: content, SiteURL: killSite}); err != nil {
		t.Fatalf("rollback to the release before: %v", err)
	}
}

func TestRollbackAfterAKilledPromotionKeepsTheWayForward(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	first := promoteFixture(t, releaseCandidate(t, "Posto A"), root).Current
	candidate := releaseCandidate(t, "Posto B")
	content, err := ArtifactContent(candidate)
	if err != nil {
		t.Fatal(err)
	}
	killed(t, 1, func(now func() time.Time) {
		_, _ = Promote(PromoteOptions{ArtifactDir: candidate, RootDir: root, SiteURL: killSite, Now: now})
	})
	for _, target := range []string{first, content} {
		if _, err := Rollback(RollbackOptions{RootDir: root, Target: target, SiteURL: killSite}); err != nil {
			t.Fatalf("rollback to %s: %v", target, err)
		}
	}
}

func TestRevocationNeedsTheIdentityOfTheLiveRelease(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	state := promoteFixture(t, espOfficialArtifact(t, "Posto A"), root)
	content := state.Current
	state.Current, state.Releases = "", nil
	if err := writeReleaseState(root, state); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(releasePath(root, content), "portal-manifest.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Withdraw(WithdrawOptions{RootDir: root, SiteURL: killSite, Reason: withdrawalRevoked}); !errors.Is(err, ErrReleaseState) {
		t.Fatalf("a revocation without an identity = %v", err)
	}
}

// The purge follows the last state write, so a kill also skips it.
func TestRecoverPurgesTheAssetsOfAKilledWithdrawal(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	fallback := promoteFixture(t, releaseCandidateWithJS(t, "Posto A", "globalThis.__searchA=1;\n"), root).Current
	second := releaseCandidateWithJS(t, "Posto B", "globalThis.__searchB=2;\n")
	promoteFixture(t, second, root)
	script, err := filepath.Glob(filepath.Join(second, "assets", "*.js"))
	if err != nil || len(script) != 1 {
		t.Fatalf("scripts = %v %v", script, err)
	}
	retained := filepath.Join(root, RetainedDir, "assets", filepath.Base(script[0]))
	killed(t, 2, func(now func() time.Time) {
		_, _ = Withdraw(WithdrawOptions{RootDir: root, Fallback: fallback, SiteURL: killSite, Now: now})
	})
	if _, err := os.Stat(retained); err != nil {
		t.Fatalf("the withdrawn page lost its script before the pointer moved: %v", err)
	}
	recoverRoot(t, root)
	if _, err := os.Stat(retained); !os.IsNotExist(err) {
		t.Fatalf("the withdrawn script is still public: %v", err)
	}
}

// The web tier answers the search files and downloads of an earlier release from
// its own folder, so a withdrawal has to take them away there too.
func TestWithdrawnReleaseLosesItsDataFiles(t *testing.T) {
	t.Parallel()
	for name, interrupted := range map[string]bool{"at once": false, "after a kill": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := releaseRoot(t)
			fallback := promoteFixture(t, releaseCandidate(t, "Posto A"), root).Current
			candidate := releaseCandidate(t, "Posto B")
			withdrawn := promoteFixture(t, candidate, root).Current
			files := func(content string) int {
				found, err := filepath.Glob(filepath.Join(releasePath(root, content), "dados", "*", "*.csv"))
				if err != nil {
					t.Fatal(err)
				}
				return len(found)
			}
			if files(withdrawn) != 3 || files(fallback) != 3 {
				t.Fatalf("downloads before = %d and %d", files(withdrawn), files(fallback))
			}
			options := WithdrawOptions{RootDir: root, Fallback: fallback, SiteURL: killSite}
			if interrupted {
				killed(t, 2, func(now func() time.Time) {
					options.Now = now
					_, _ = Withdraw(options)
				})
				recoverRoot(t, root)
			} else if _, err := Withdraw(options); err != nil {
				t.Fatal(err)
			}
			if files(withdrawn) != 0 || files(fallback) != 3 {
				t.Fatalf("downloads after = %d and %d, want only those of the fallback", files(withdrawn), files(fallback))
			}
			// A pause can end: the same content comes back whole.
			promoteFixture(t, candidate, root)
			if release := currentFixture(t, root); release.ContentSHA256 != withdrawn || files(withdrawn) != 3 {
				t.Fatalf("current = %s with %d downloads", release.ContentSHA256, files(withdrawn))
			}
		})
	}
}

// An official-only site must not show a wider release after a withdrawal.
func TestRecoverOfficialOnlyHasNoFallback(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Posto sem multas"), root)
	content := promoteFixture(t, espOfficialArtifact(t, "Posto com multas"), root).Current
	killed(t, 2, func(now func() time.Time) {
		_, _ = Withdraw(WithdrawOptions{RootDir: root, SiteURL: killSite, Reason: withdrawalRevoked, Now: now})
	})
	if err := switchCurrent(root, releaseName(content)); err != nil {
		t.Fatal(err)
	}
	if repaired, err := Recover(RecoverOptions{RootDir: root, SiteURL: killSite, OfficialOnly: true}); !repaired || err != nil {
		t.Fatalf("recovery = %v %v", repaired, err)
	}
	if current, exists, err := readCurrent(root); exists || err != nil {
		t.Fatalf("official-only withdrawal serves %q %v", current, err)
	}
}

// A pause must not turn a revocation into something that can be published.
func TestWithdrawingAgainKeepsTheRevocation(t *testing.T) {
	t.Parallel()
	root := releaseRoot(t)
	content := promoteFixture(t, espOfficialArtifact(t, "Posto A"), root).Current
	killed(t, 2, func(now func() time.Time) {
		_, _ = Withdraw(WithdrawOptions{RootDir: root, SiteURL: killSite, Reason: withdrawalRevoked, Now: now})
	})
	if err := switchCurrent(root, releaseName(content)); err != nil {
		t.Fatal(err)
	}
	state, err := Withdraw(WithdrawOptions{RootDir: root, SiteURL: killSite})
	if err != nil {
		t.Fatal(err)
	}
	if entry, _ := findRelease(state, content); entry.WithdrawalReason != withdrawalRevoked {
		t.Fatalf("reason after a pause = %q", entry.WithdrawalReason)
	}
}

func TestRecoverLeavesAHealthyRootAlone(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()
	if repaired, err := Recover(RecoverOptions{RootDir: empty, SiteURL: killSite}); repaired || err != nil {
		t.Fatalf("empty root = %v %v", repaired, err)
	}
	root := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Posto A"), root)
	unlock, err := lockRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	// A healthy root needs no lock, so an operator's long prune does not
	// postpone the refresh.
	if repaired, err := Recover(RecoverOptions{RootDir: root, SiteURL: killSite}); repaired || err != nil {
		t.Fatalf("healthy root = %v %v", repaired, err)
	}
}
