package registrysync

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

// Refusal holds a whole edition: it is not published, and the last good one
// stays. Reason is a code of contracts/testdata/anp-source.
type Refusal struct{ Reason string }

func (r Refusal) Error() string { return "registry edition held: " + r.Reason }

// refusedFolder is where the newest refused edition stays for whoever looks into
// it: the reason and the start of the hash of the file. The name is no hash, so
// nothing takes the folder for an edition that waits.
var refusedFolder = regexp.MustCompile(`^refused-[a-z-]+-[0-9a-f]{12}$`)

// setAside moves a refused edition out of the way of the next one.
func (r *Runner) setAside(dir string, refusal Refusal, source string) error {
	if err := cleanTemporary(r.Root, refusedFolder.String()); err != nil {
		return errors.Join(refusal, err)
	}
	if err := os.Rename(dir, filepath.Join(r.Root, "refused-"+refusal.Reason+"-"+source[:12])); err != nil {
		return errors.Join(refusal, err)
	}
	r.event("edition_set_aside")
	if err := syncDir(r.Root); err != nil {
		return errors.Join(refusal, err)
	}
	return refusal
}

// setPendingAside does it with a frozen edition. The state comes first: a process
// that ends between both leaves a folder that the next run takes for pending.
func (r *Runner) setPendingAside(s *state, refusal Refusal) error {
	pending := *s.Pending
	dir, err := snapshotDir(r.Root, pending)
	if err != nil {
		return errors.Join(refusal, err)
	}
	raw, _ := json.Marshal(pending)
	if err := atomicFile(dir, "snapshot.json", raw); err != nil {
		return errors.Join(refusal, err)
	}
	s.Pending = nil
	if err := saveState(r.Root, *s); err != nil {
		return errors.Join(refusal, err)
	}
	return r.setAside(dir, refusal, pending.SourceHash)
}

// takeUpRefused makes the refused edition pending again when ANP still publishes
// it and it was already loaded. What the database refuses can be right after a
// correction, and another edition of the same content would add a row for every
// station. After a newer good edition its facts would count as old ones.
func (r *Runner) takeUpRefused(s *state, fingerprint string) (bool, error) {
	entries, err := os.ReadDir(r.Root)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		dir := filepath.Join(r.Root, entry.Name())
		if !entry.IsDir() || !refusedFolder.MatchString(entry.Name()) {
			continue
		}
		var refused Snapshot
		raw, err := smallFile(filepath.Join(dir, "snapshot.json"), 4096)
		if err != nil || json.Unmarshal(raw, &refused) != nil || refused.Fingerprint != fingerprint ||
			!validHash(refused.Key) || !validHash(refused.ManifestHash) || r.validateFiles(dir, refused) != nil {
			continue
		}
		if s.Success != nil && !refused.fetched().After(s.Success.fetched()) {
			continue
		}
		if err := os.Rename(dir, filepath.Join(r.Root, refused.Key)); err != nil {
			return false, err
		}
		if err := syncDir(r.Root); err != nil {
			return false, err
		}
		s.Pending = &refused
		return true, saveState(r.Root, *s)
	}
	return false, nil
}
