package portalgen

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Release retention (B-BR-ESP-REL-01, docs/operations/portal-releases.md).
// A release folder stays on disk only while something can still serve it:
// the current release, the rollback target (previous, unless withdrawn) and
// the release a source withdrawal falls back to. Everything else under
// releases/ that the release tool created is removed after each promotion. State entries of
// removed releases are dropped, except withdrawn or revoked ones: those stay
// as tombstones so that content can never be served again by hash.

// Keep reasons.
const (
	KeepCurrent            = "current"
	KeepPrevious           = "previous"
	KeepWithdrawalFallback = "withdrawal-fallback"
)

// Removal reasons.
const (
	PruneSuperseded  = "superseded"  // listed in state, no longer servable
	PruneWithdrawn   = "withdrawn"   // folder removed, state tombstone kept
	PruneUntracked   = "untracked"   // release folder missing from state
	PruneInterrupted = "interrupted" // leftover of a crashed promote or prune
)

const (
	releaseTmpPrefix   = ".tmp-"
	releasePrunePrefix = ".prune-"
)

// ErrReleasePrune reports that stale releases could not all be removed.
// Serving is unaffected, and a rerun finishes the cleanup.
var ErrReleasePrune = errors.New("portal release: stale release cleanup incomplete")

type PruneOptions struct {
	RootDir string
	// DryRun measures and reports without taking the release lock or
	// changing anything on disk.
	DryRun bool
	// MaxReleases bounds one run to that many folders, oldest first, so a
	// large backlog can be removed in batches; 0 removes everything stale.
	// Entries of deferred folders stay in the state until their turn.
	MaxReleases int
	// SkipMeasure lists folders without counting their files. Counting
	// stats every file (~180k per national release), which takes hours on
	// a slow shared disk; the plan itself needs no file reads.
	SkipMeasure bool
	// Context optionally ends the removal between two files; the next run
	// deletes the rest.
	Context context.Context
}

// ReleaseUsage counts what a removal returns to the filesystem. Files and
// Bytes are regular files and their apparent size. FreedInodes and
// FreedBytes count directories plus files with no other hard link (assets
// also linked into a retained generation stay on disk), so they are a lower
// bound of the space returned.
type ReleaseUsage struct {
	Files       int64
	Bytes       int64
	FreedInodes int64
	FreedBytes  int64
}

func (u *ReleaseUsage) add(other ReleaseUsage) {
	u.Files += other.Files
	u.Bytes += other.Bytes
	u.FreedInodes += other.FreedInodes
	u.FreedBytes += other.FreedBytes
}

type KeptRelease struct {
	ContentSHA256 string
	Reason        string
	PromotedAt    string
}

type PrunedEntry struct {
	Name          string
	ContentSHA256 string
	Reason        string
	PromotedAt    string
	Usage         ReleaseUsage
}

type PruneReport struct {
	DryRun              bool
	Kept                []KeptRelease
	Removed             []PrunedEntry
	Untouched           []string
	DroppedStateEntries int
	Tombstones          int
	// Deferred counts stale folders left for a later run by MaxReleases.
	Deferred int
	// Measured reports whether Usage and Total were counted.
	Measured bool
	Total    ReleaseUsage
}

// WithdrawalFallback is the release a source withdrawal falls back to: the
// newest non-withdrawn release without an official pin, other than current.
// An official-only pipeline never falls back; the caller decides that.
func WithdrawalFallback(state ReleaseState, current string) string {
	for i := len(state.Releases) - 1; i >= 0; i-- {
		release := state.Releases[i]
		if release.ContentSHA256 == current || release.Withdrawn || release.OfficialRevisionID != "" {
			continue
		}
		return release.ContentSHA256
	}
	return ""
}

func releasesToKeep(state ReleaseState, current string) map[string]string {
	keep := map[string]string{}
	add := func(content, reason string) {
		if content == "" {
			return
		}
		if _, ok := keep[content]; !ok {
			keep[content] = reason
		}
	}
	add(current, KeepCurrent)
	// A withdrawn release is not a rollback target, whatever the state calls it.
	if previous, ok := findRelease(state, state.Previous); !ok || !tombstone(state, previous) {
		add(state.Previous, KeepPrevious)
	}
	add(WithdrawalFallback(state, current), KeepWithdrawalFallback)
	return keep
}

// PruneReleases removes release folders that can no longer be served. It is
// idempotent. Without DryRun it must run as the owner of the release root
// (the worker's uid), so the state it rewrites stays readable to the worker.
func PruneReleases(opts PruneOptions) (PruneReport, error) {
	if opts.RootDir == "" {
		return PruneReport{DryRun: opts.DryRun}, fmt.Errorf("portal release: root is required")
	}
	info, err := os.Lstat(opts.RootDir)
	if err != nil {
		return PruneReport{DryRun: opts.DryRun}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return PruneReport{DryRun: opts.DryRun}, fmt.Errorf("portal release: root must be a directory, not a symlink")
	}
	if opts.MaxReleases < 0 {
		return PruneReport{DryRun: opts.DryRun}, fmt.Errorf("portal release: max releases must not be negative")
	}
	if opts.DryRun {
		plan, err := planPrune(opts.RootDir, opts.MaxReleases)
		if err != nil {
			return PruneReport{DryRun: true}, err
		}
		report := plan.report
		report.DryRun = true
		if !opts.SkipMeasure {
			if err := measurePrune(opts.RootDir, &report); err != nil {
				return report, err
			}
		}
		return report, nil
	}
	if err := requireRootOwner(opts.RootDir, info); err != nil {
		return PruneReport{}, err
	}
	unlock, err := lockRelease(opts.RootDir)
	if err != nil {
		return PruneReport{}, err
	}
	defer unlock()
	report, _, err := pruneReleasesLocked(opts.Context, opts.RootDir, !opts.SkipMeasure, opts.MaxReleases)
	return report, err
}

// pruneAfterPromote runs under the promotion lock once the new state is
// committed. A failure keeps the committed promotion and says so.
func pruneAfterPromote(ctx context.Context, root string, state ReleaseState) (ReleaseState, error) {
	_, pruned, err := pruneReleasesLocked(ctx, root, false, 0)
	if pruned.SchemaVersion != "" {
		state = pruned
	}
	if err != nil {
		if !errors.Is(err, ErrReleasePrune) {
			err = errors.Join(ErrReleasePrune, err)
		}
		return state, fmt.Errorf("portal release: promotion committed; run portalrelease prune: %w", err)
	}
	return state, nil
}

// prunePlan is what a prune would remove and the state it would leave.
type prunePlan struct {
	report PruneReport
	state  ReleaseState
	next   ReleaseState
}

func planPrune(root string, limit int) (prunePlan, error) {
	var plan prunePlan
	state, ok := LoadReleaseState(root)
	if !ok {
		return plan, ErrReleaseState
	}
	current, exists, err := readCurrent(root)
	if err != nil {
		return plan, err
	}
	if !exists {
		return plan, ErrNoCurrentRelease
	}
	if release, ok := findRelease(state, current); state.Current != current || !ok || release.Withdrawn {
		return plan, ErrReleaseState
	}
	keep := releasesToKeep(state, current)
	for _, reason := range []string{KeepCurrent, KeepPrevious, KeepWithdrawalFallback} {
		for content, why := range keep {
			if why != reason {
				continue
			}
			release, _ := findRelease(state, content)
			plan.report.Kept = append(plan.report.Kept, KeptRelease{ContentSHA256: content, Reason: reason, PromotedAt: release.PromotedAt})
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, ReleaseDir))
	if err != nil {
		return plan, err
	}
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case entry.IsDir() && (strings.HasPrefix(name, releaseTmpPrefix) || strings.HasPrefix(name, releasePrunePrefix)):
			plan.report.Removed = append(plan.report.Removed, PrunedEntry{Name: name, Reason: PruneInterrupted})
		case entry.IsDir() && validReleaseName(name):
			content := "sha256:" + name
			if _, ok := keep[content]; ok {
				continue
			}
			removed := PrunedEntry{Name: name, ContentSHA256: content, Reason: PruneUntracked}
			if release, ok := findRelease(state, content); ok {
				removed.PromotedAt = release.PromotedAt
				removed.Reason = PruneSuperseded
				if tombstone(state, release) {
					removed.Reason = PruneWithdrawn
				}
			}
			plan.report.Removed = append(plan.report.Removed, removed)
		default:
			plan.report.Untouched = append(plan.report.Untouched, name)
		}
	}
	// Oldest first; leftovers and untracked folders have no promotion time.
	sort.SliceStable(plan.report.Removed, func(i, j int) bool {
		return plan.report.Removed[i].PromotedAt < plan.report.Removed[j].PromotedAt
	})
	deferred := map[string]bool{}
	if limit > 0 && len(plan.report.Removed) > limit {
		for _, entry := range plan.report.Removed[limit:] {
			deferred[entry.Name] = true
		}
		plan.report.Deferred = len(plan.report.Removed) - limit
		plan.report.Removed = plan.report.Removed[:limit]
	}
	plan.state = state
	plan.next = state
	plan.next.Releases = make([]Release, 0, len(state.Releases))
	for _, release := range state.Releases {
		_, kept := keep[release.ContentSHA256]
		switch {
		case kept:
		case tombstone(state, release):
			plan.report.Tombstones++
		case deferred[releaseName(release.ContentSHA256)]:
			// Still on disk until a later batch removes it.
		default:
			plan.report.DroppedStateEntries++
			continue
		}
		plan.next.Releases = append(plan.next.Releases, release)
	}
	return plan, nil
}

// tombstone reports a state entry that must outlive its folder: a withdrawn
// release, or one carrying a revoked official identity even without the
// withdrawal mark (legacy states). Both keep refusing promotion and rollback.
func tombstone(state ReleaseState, release Release) bool {
	return release.Withdrawn || revokedOfficial(state, release)
}

func measurePrune(root string, report *PruneReport) error {
	report.Measured = true
	report.Total = ReleaseUsage{}
	for i := range report.Removed {
		usage, err := measureTree(filepath.Join(root, ReleaseDir, report.Removed[i].Name))
		if err != nil {
			return err
		}
		report.Removed[i].Usage = usage
		report.Total.add(usage)
	}
	return nil
}

// pruneReleasesLocked runs under the release lock. Stale folders first leave
// the release namespace by rename (fast and atomic), then the state drops
// their entries, then the folders are deleted. A crash at any point leaves
// only .prune- folders that the next run deletes.
func pruneReleasesLocked(ctx context.Context, root string, measure bool, limit int) (PruneReport, ReleaseState, error) {
	plan, err := planPrune(root, limit)
	if err != nil {
		return PruneReport{}, ReleaseState{}, err
	}
	report := plan.report
	if measure {
		if err := measurePrune(root, &report); err != nil {
			return report, plan.state, err
		}
	}
	releases := filepath.Join(root, ReleaseDir)
	doomed := make([]string, 0, len(report.Removed))
	for _, entry := range report.Removed {
		path := filepath.Join(releases, entry.Name)
		if entry.Reason == PruneInterrupted {
			doomed = append(doomed, path)
			continue
		}
		suffix, err := randomSuffix()
		if err != nil {
			return report, plan.state, err
		}
		target := filepath.Join(releases, releasePrunePrefix+entry.Name+"-"+suffix)
		if err := os.Rename(path, target); err != nil {
			return report, plan.state, fmt.Errorf("%w: %v", ErrReleasePrune, err)
		}
		doomed = append(doomed, target)
	}
	if len(doomed) > 0 {
		if err := syncDir(releases); err != nil {
			return report, plan.state, fmt.Errorf("%w: %v", ErrReleasePrune, err)
		}
	}
	state := plan.state
	if report.DroppedStateEntries > 0 {
		if err := writeReleaseState(root, plan.next); err != nil {
			return report, plan.state, fmt.Errorf("%w: %v", ErrReleasePrune, err)
		}
		state = plan.next
	}
	failed := 0
	var first error
	for _, path := range doomed {
		if err := RemoveTree(ctx, path); err != nil {
			failed++
			if first == nil {
				first = err
			}
		}
	}
	if len(doomed) > 0 {
		_ = syncDir(releases)
	}
	if failed > 0 {
		return report, state, fmt.Errorf("%w: %d of %d folders: %v", ErrReleasePrune, failed, len(doomed), first)
	}
	return report, state, nil
}

func measureTree(path string) (ReleaseUsage, error) {
	var usage ReleaseUsage
	err := filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			usage.FreedInodes++
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			usage.FreedInodes++
			return nil
		}
		usage.Files++
		usage.Bytes += info.Size()
		links, allocated := uint64(1), info.Size()
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			links, allocated = uint64(stat.Nlink), int64(stat.Blocks)*512
		}
		if links <= 1 {
			usage.FreedInodes++
			usage.FreedBytes += allocated
		}
		return nil
	})
	return usage, err
}

// requireRootOwner refuses to mutate a root owned by another uid: a state
// file rewritten by root (mode 0600) would lock the worker out of it.
func requireRootOwner(root string, info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if uid := os.Geteuid(); uint64(uid) != uint64(stat.Uid) {
		return fmt.Errorf("portal release: run as the release root owner (uid %d), not uid %d", stat.Uid, uid)
	}
	return nil
}
