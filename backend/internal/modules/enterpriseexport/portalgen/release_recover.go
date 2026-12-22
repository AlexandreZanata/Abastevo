package portalgen

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type RecoverOptions struct {
	RootDir string
	SiteURL string
	// OfficialOnly finishes a withdrawal without a fallback release.
	OfficialOnly bool
	Now          func() time.Time
}

// Recover finishes an operation that died between the pointer and state.json.
// Without it every later refresh fails, withdrawals included, until a person
// repairs the root. It reports whether it changed anything.
//
// A pointer moves only to a release that was verified in place, so the hash of
// its manifest is enough to rebuild a missing entry. A withdrawn release and a
// revoked official identity are never accepted back.
func Recover(opts RecoverOptions) (bool, error) {
	// A healthy root takes no lock: a long prune must not hold up a refresh.
	if found, err := findInterrupted(opts.RootDir); err != nil || found.kind == nothingInterrupted {
		return false, err
	}
	unlock, err := lockRelease(opts.RootDir)
	if err != nil {
		return false, err
	}
	defer unlock()
	found, err := findInterrupted(opts.RootDir)
	if err != nil {
		return false, err
	}
	state := found.state
	switch found.kind {
	case withdrawalBeforePointer:
		fallback := ""
		if !opts.OfficialOnly {
			fallback = WithdrawalFallback(state, found.current)
		}
		_, err := withdrawLocked(WithdrawOptions{
			RootDir: opts.RootDir, SiteURL: opts.SiteURL, Fallback: fallback, OfficialOnly: opts.OfficialOnly, Now: opts.Now,
		})
		return err == nil, err
	case withdrawalWithoutPointer:
		state.Previous, state.Current = state.Current, ""
	case pointerAhead:
		if state, err = reconcileState(opts.RootDir, state, found.current); err != nil {
			return false, err
		}
	default:
		return false, nil
	}
	if err := writeReleaseState(opts.RootDir, state); err != nil {
		return false, err
	}
	if left, ok := findRelease(state, state.Previous); ok && left.Withdrawn {
		return true, purgeWithdrawnAssets(opts.RootDir, state)
	}
	return true, nil
}

type interruptedKind int

const (
	nothingInterrupted       interruptedKind = iota
	pointerAhead                             // The pointer moved, the state did not.
	withdrawalBeforePointer                  // Marked as withdrawn, still served.
	withdrawalWithoutPointer                 // Marked, no longer served, state not closed.
)

type interrupted struct {
	kind    interruptedKind
	state   ReleaseState
	current string
}

func findInterrupted(root string) (interrupted, error) {
	state, ok := LoadReleaseState(root)
	if !ok {
		return interrupted{}, nil // Nothing to compare the pointer with.
	}
	current, exists, err := readCurrent(root)
	if err != nil {
		return interrupted{}, err
	}
	found := interrupted{state: state, current: current}
	recorded, _ := findRelease(state, state.Current)
	switch {
	case !exists && recorded.Withdrawn:
		found.kind = withdrawalWithoutPointer
	case exists && current != state.Current:
		found.kind = pointerAhead
	case exists && recorded.Withdrawn:
		found.kind = withdrawalBeforePointer
	}
	return found, nil
}

// reconcileState makes the state name the release that the pointer serves.
func reconcileState(root string, state ReleaseState, current string) (ReleaseState, error) {
	if current == "" || current == state.Current {
		return state, nil
	}
	entry, known := findRelease(state, current)
	if !known {
		manifest, err := readPortalManifest(releasePath(root, current))
		if err != nil {
			return state, fmt.Errorf("%w: %w", ErrReleaseState, err)
		}
		if digest, err := manifestContentDigest(manifest); err != nil || digest != current {
			return state, fmt.Errorf("%w: the live release does not match its hash", ErrReleaseState)
		}
		stored, err := os.Stat(filepath.Join(releasePath(root, current), "portal-manifest.json"))
		if err != nil {
			return state, err
		}
		pointer, err := os.Lstat(filepath.Join(root, ReleasePointer))
		if err != nil {
			return state, err
		}
		// The same numbers as VerifyResult, which counts the manifest too.
		entry = releaseMetadata(manifest)
		entry.ContentSHA256 = current
		entry.Pages, entry.Files, entry.Bytes = manifest.Pages, len(manifest.Files)+1, stored.Size()
		for _, file := range manifest.Files {
			entry.Bytes += file.Bytes
		}
		// The pointer was created when the release went live.
		entry.PromotedAt = pointer.ModTime().UTC().Format(time.RFC3339)
	}
	if entry.Withdrawn {
		return state, ErrReleaseWithdrawn
	}
	if revokedOfficial(state, entry) {
		return state, ErrOfficialRevoked
	}
	return updateRelease(state, entry, current, state.Current), nil
}
