package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

const (
	refreshCandidates     = "candidates"
	candidateRecordSchema = "enterprise-portal-candidate-v1"
)

// candidateRecord is the file "<candidate>.json" beside a finished candidate.
// It names everything the candidate was built from, so a run stopped after the
// generation continues with the promotion. The promotion still verifies every
// file, whatever the record says.
type candidateRecord struct {
	SchemaVersion       string `json:"schema_version"`
	GenerationKey       string `json:"generation_key"`
	ExportContentSHA256 string `json:"export_content_sha256"`
	SourceRevisionID    string `json:"source_revision_id"`
	SourceLeaseID       string `json:"source_lease_id"`
	SourceEdition       string `json:"source_edition"`
	SourceChecksum      string `json:"source_checksum"`
	ContentSHA256       string `json:"content_sha256"`
	BuiltAt             string `json:"built_at"`
	PageIndexSHA256     string `json:"page_index_sha256,omitempty"`
	GenerationSeconds   int64  `json:"generation_seconds"`
}

func newCandidateRecord(generationKey string, state State) candidateRecord {
	record := candidateRecord{
		SchemaVersion: candidateRecordSchema, GenerationKey: generationKey,
		ExportContentSHA256: state.ContentSHA256,
	}
	if state.Official != nil {
		record.SourceRevisionID = state.Official.RevisionID
		record.SourceLeaseID = state.Official.LeaseID
		record.SourceEdition = state.Official.Edition
		record.SourceChecksum = state.Official.SourceChecksum
	}
	return record
}

// sameInputs reports whether both records come from equal build inputs.
func (c candidateRecord) sameInputs(other candidateRecord) bool {
	c.ContentSHA256, c.BuiltAt, c.GenerationSeconds = "", "", 0
	other.ContentSHA256, other.BuiltAt, other.GenerationSeconds = "", "", 0
	c.PageIndexSHA256, other.PageIndexSHA256 = "", ""
	return c == other
}

func candidateRecordPath(candidate string) string { return candidate + ".json" }

func writeCandidateRecord(candidate string, record candidateRecord) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Dir(candidate), ".candidate-*.tmp", filepath.Base(candidateRecordPath(candidate)), append(raw, '\n'))
}

// reusableCandidate returns the newest finished candidate built from the
// wanted inputs. The caller holds the refresh lock.
func reusableCandidate(root string, want candidateRecord) (string, candidateRecord, bool) {
	dir := filepath.Join(root, refreshCandidates)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", candidateRecord{}, false
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "portal-") {
			continue
		}
		candidate := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(candidateRecordPath(candidate))
		if err != nil {
			continue
		}
		var record candidateRecord
		if json.Unmarshal(raw, &record) != nil || !record.sameInputs(want) {
			continue
		}
		if content, err := portalgen.ArtifactContent(candidate); err != nil || content != record.ContentSHA256 {
			continue
		}
		return candidate, record, true
	}
	return "", candidateRecord{}, false
}

// dropCandidate removes the record before the folder: a removal that is killed
// halfway leaves a folder that nothing can reuse.
func dropCandidate(ctx context.Context, candidate string) error {
	if err := os.Remove(candidateRecordPath(candidate)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return portalgen.RemoveTree(ctx, candidate)
}

func refreshCandidateDir(root string, now time.Time) (string, error) {
	dir := filepath.Join(root, refreshCandidates)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, "portal-"+now.UTC().Format("20060102T150405Z")+"-"+hex.EncodeToString(random[:])), nil
}

// cleanRefreshCandidates removes what earlier runs left behind, except keep.
// The refresh lock is held, so nobody else reads or writes these folders.
func cleanRefreshCandidates(ctx context.Context, root, keep string) error {
	dir := filepath.Join(root, refreshCandidates)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		// ".portal-" is the generator's temporary folder; a process that stops during a build leaves it behind.
		if !strings.HasPrefix(strings.TrimPrefix(entry.Name(), "."), "portal-") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if keep != "" && (path == keep || path == candidateRecordPath(keep)) {
			continue
		}
		if entry.IsDir() {
			err = dropCandidate(ctx, path)
		} else {
			err = portalgen.RemoveTree(ctx, path)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// release names the inputs on the release entry.
func (c candidateRecord) release(servingKey string) portalgen.ReleaseInputs {
	return portalgen.ReleaseInputs{
		GenerationKey: c.GenerationKey, ExportContentSHA256: c.ExportContentSHA256, ServingKey: servingKey,
	}
}
