package portalgen

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	archiveFolder    = "follower"
	archiveFile      = "release.tar.gz"
	archiveReceipt   = "receipt.json"
	manifestFile     = "portal-manifest.json"
	maxManifestBytes = 128 << 20
)

type ArchiveReceipt struct {
	Deployment string `json:"deployment"`
	Content    string `json:"content_sha256"`
	State      string `json:"state_sha256"`
	Archive    string `json:"archive_sha256"`
	Bytes      int64  `json:"bytes"`
}

var errArchive = errors.New("portal release: incomplete or invalid archive")

// archiveHead only reads the pointer and small state. Even when a withdrawal is
// interrupted between the tombstone and the switch, the old hash is refused.
func archiveHead(root, deployment string) (ArchiveReceipt, ReleaseState, error) {
	var receipt ArchiveReceipt
	var state ReleaseState
	if root == "" || len(deployment) != 40 || strings.ToLower(deployment) != deployment {
		return receipt, state, ErrReleaseFence
	}
	if _, err := hex.DecodeString(deployment); err != nil {
		return receipt, state, ErrReleaseFence
	}
	content, exists, err := readCurrent(root)
	if err != nil {
		return receipt, state, err
	}
	if !exists {
		return receipt, state, ErrNoCurrentRelease
	}
	raw, err := os.ReadFile(filepath.Join(root, ReleaseStateFile))
	if err != nil || json.Unmarshal(raw, &state) != nil || state.SchemaVersion != ReleaseStateSchema || state.Current != content {
		return receipt, state, ErrReleaseState
	}
	release, found := findRelease(state, content)
	if !found || release.Withdrawn || revokedOfficial(state, release) {
		return receipt, state, ErrReleaseWithdrawn
	}
	return ArchiveReceipt{Deployment: deployment, Content: content, State: digestBytes(raw)}, state, nil
}

func (r ArchiveReceipt) matches(head ArchiveReceipt) bool {
	return r.Content == head.Content && r.State == head.State && r.Deployment == head.Deployment &&
		validSHA256Prefix(r.Archive) && r.Bytes > 0
}

func readArchive(dir string) (ArchiveReceipt, error) {
	var receipt ArchiveReceipt
	raw, err := os.ReadFile(filepath.Join(dir, archiveReceipt))
	if err != nil || json.Unmarshal(raw, &receipt) != nil {
		return receipt, errArchive
	}
	info, err := os.Lstat(filepath.Join(dir, archiveFile))
	if err != nil || !info.Mode().IsRegular() || info.Size() != receipt.Bytes {
		return receipt, errArchive
	}
	return receipt, nil
}

// PackArchive reads each promoted file once at low host priority. It must not
// hold the promotion lock while streaming: a withdrawal always takes priority.
func PackArchive(root, deployment string) (ArchiveReceipt, error) {
	var empty ArchiveReceipt
	if root == "" {
		return empty, ErrReleaseState
	}
	dir := filepath.Join(root, archiveFolder)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return empty, err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return empty, ErrReleaseState
	}
	unlock, err := lockRelease(dir)
	if err != nil {
		return empty, err
	}
	defer unlock()
	// The private pack lock also protects these two fixed staging names.
	body, note := filepath.Join(dir, ".building"), filepath.Join(dir, ".receipt")
	for _, path := range []string{body, note} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return empty, err
		}
	}
	head, state, err := archiveHead(root, deployment)
	if err != nil {
		if errors.Is(err, ErrNoCurrentRelease) || errors.Is(err, ErrReleaseWithdrawn) {
			for _, name := range []string{archiveReceipt, archiveFile} {
				if e := os.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
					return empty, e
				}
			}
		}
		return empty, err
	}
	if receipt, err := readArchive(dir); err == nil && receipt.matches(head) {
		return receipt, nil
	}
	defer os.Remove(body)
	defer os.Remove(note)
	release, _ := findRelease(state, head.Content)
	receipt := head
	if err := writeArchive(body, releasePath(root, head.Content), release, &receipt); err != nil {
		return empty, err
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return empty, err
	}
	if err := os.WriteFile(note, raw, 0o600); err != nil {
		return empty, err
	}
	releaseLock, err := lockRelease(root)
	if err != nil {
		return empty, err
	}
	defer releaseLock()
	if now, _, err := archiveHead(root, deployment); err != nil || now != head {
		return empty, ErrReleaseFence
	}
	// Readers compare the digest and both reads of the receipt, so an
	// interruption between renames can only make the copy unavailable.
	if err := os.Rename(body, filepath.Join(dir, archiveFile)); err != nil {
		return empty, err
	}
	if err := os.Rename(note, filepath.Join(dir, archiveReceipt)); err != nil {
		return empty, err
	}
	return receipt, syncDir(dir)
}

func writeArchive(path, dir string, release Release, receipt *ArchiveReceipt) error {
	raw, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return err
	}
	files, err := archiveManifest(raw, release)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	sum := sha256.New()
	z, err := gzip.NewWriterLevel(io.MultiWriter(out, sum), gzip.BestSpeed)
	if err != nil {
		return err
	}
	stream := tar.NewWriter(z)
	if err := stream.WriteHeader(&tar.Header{Name: manifestFile, Size: int64(len(raw)), Mode: 0o600}); err != nil {
		return err
	}
	if _, err := stream.Write(raw); err != nil {
		return err
	}
	source, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer source.Close()
	buffer := make([]byte, 64<<10)
	for _, file := range files {
		if err := stream.WriteHeader(&tar.Header{Name: file.Path, Size: file.Bytes, Mode: 0o600}); err != nil {
			return err
		}
		info, err := source.Lstat(file.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.Bytes {
			return errArchive
		}
		in, err := source.Open(file.Path)
		if err != nil {
			return err
		}
		err = copyChecked(stream, in, file, buffer)
		in.Close()
		if err != nil {
			return err
		}
	}
	if err := stream.Close(); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	receipt.Archive = "sha256:" + hex.EncodeToString(sum.Sum(nil))
	if receipt.Bytes, err = out.Seek(0, io.SeekCurrent); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return out.Close()
}

// The release's content hash binds all file names, sizes, hashes and the
// official source identity. Neither the tar headers nor the copy confer trust.
func archiveManifest(raw []byte, release Release) ([]FileDigest, error) {
	var manifest Manifest
	if len(raw) > maxManifestBytes || json.Unmarshal(raw, &manifest) != nil || manifest.SchemaVersion != SchemaVersion ||
		manifest.ContentSHA256 != release.ContentSHA256 || len(manifest.Files)+1 != release.Files ||
		manifest.Pages != release.Pages || release.Files > defaultMaxPages+DefaultMaxFilesMargin ||
		release.Bytes > defaultMaxBytes {
		return nil, errArchive
	}
	digest, err := manifestContentDigest(manifest)
	meta := releaseMetadata(manifest)
	if err != nil || digest != release.ContentSHA256 ||
		meta.OfficialRevisionID != release.OfficialRevisionID || meta.OfficialLeaseID != release.OfficialLeaseID {
		return nil, errArchive
	}
	total := int64(len(raw))
	prior := ""
	for _, file := range manifest.Files {
		if file.Path <= prior || file.Path == manifestFile || safeRelPath(file.Path) != nil ||
			!validSHA256Prefix(file.SHA256) || file.Bytes < 0 || file.Bytes > defaultMaxBytes-total {
			return nil, errArchive
		}
		total += file.Bytes
		prior = file.Path
	}
	if total != release.Bytes {
		return nil, errArchive
	}
	return manifest.Files, nil
}

func copyChecked(dst io.Writer, src io.Reader, file FileDigest, buffer []byte) error {
	sum := sha256.New()
	n, err := io.CopyBuffer(io.MultiWriter(dst, sum), io.LimitReader(src, file.Bytes+1), buffer)
	if err != nil {
		return err
	}
	if n != file.Bytes || "sha256:"+hex.EncodeToString(sum.Sum(nil)) != file.SHA256 {
		return errArchive
	}
	return nil
}

// RestoreArchive is an operator action on a cold follower. The independent
// authority is the frozen primary pointer and state, never a timer's snapshot.
func RestoreArchive(root, authority, deployment string) error {
	if root == "" || authority == "" || inside(root, authority) || inside(authority, root) {
		return ErrReleaseFence
	}
	head, state, err := archiveHead(authority, deployment)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, archiveFolder)
	receipt, err := readArchive(dir)
	if err != nil || !receipt.matches(head) {
		return ErrReleaseFence
	}
	if err := ensurePrivateRoot(root); err != nil {
		return err
	}
	unlock, err := lockRelease(root)
	if err != nil {
		return err
	}
	defer unlock()
	// A previous primary may have its own tombstones, retained assets or
	// addressable downloads. Never overwrite or merge those trees by guess.
	for _, name := range []string{ReleaseStateFile, ReleasePointer, RetainedDir, retainedGenerationsDir} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			return ErrReleaseFence
		}
	}
	if entries, err := os.ReadDir(filepath.Join(root, ReleaseDir)); err != nil || len(entries) != 0 {
		return ErrReleaseFence
	}
	tmp, err := os.MkdirTemp(root, ".unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	release, _ := findRelease(state, head.Content)
	if err := extractArchive(filepath.Join(dir, archiveFile), tmp, receipt, release); err != nil {
		return err
	}
	if releaseSyncOnce {
		if err := syncFilesystem(tmp); err != nil {
			return err
		}
	}
	if now, _, err := archiveHead(authority, deployment); err != nil || now != head {
		return ErrReleaseFence
	}
	// Only the current release crossed the link. Preserve the full revocation
	// ledger, without advertising rollback targets whose bytes are absent.
	state.Previous = ""
	kept := []Release{release}
	for _, r := range state.Releases {
		if r.Withdrawn || revokedOfficial(state, r) {
			kept = append(kept, r)
		}
	}
	state.Releases = kept
	if err := os.Rename(tmp, releasePath(root, head.Content)); err != nil {
		return err
	}
	if err := syncDir(filepath.Join(root, ReleaseDir)); err != nil {
		return err
	}
	if _, err := rebuildRetained(root, state, []string{head.Content}, 1, 0, false); err != nil {
		return err
	}
	if err := writeReleaseState(root, state); err != nil {
		return err
	}
	return switchCurrent(root, releaseName(head.Content))
}

func extractArchive(path, dst string, receipt ArchiveReceipt, release Release) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	sum := sha256.New()
	input := bufio.NewReader(io.TeeReader(in, sum))
	z, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer z.Close()
	z.Multistream(false)
	stream := tar.NewReader(z)
	header, err := stream.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Name != manifestFile || header.Size > maxManifestBytes {
		return errArchive
	}
	raw, err := io.ReadAll(stream)
	if err != nil {
		return err
	}
	files, err := archiveManifest(raw, release)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dst, manifestFile), raw, 0o600); err != nil {
		return err
	}
	buf := make([]byte, 64<<10)
	for _, file := range files {
		header, err := stream.Next()
		if err != nil || header.Typeflag != tar.TypeReg || header.Name != file.Path || header.Size != file.Bytes {
			return errArchive
		}
		name := filepath.Join(dst, file.Path)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		err = copyChecked(out, stream, file, buf)
		if err == nil && !releaseSyncOnce {
			err = out.Sync()
		}
		if closeErr := out.Close(); err != nil || closeErr != nil {
			return errors.Join(err, closeErr)
		}
	}
	if _, err := stream.Next(); err != io.EOF {
		return errArchive
	}
	if n, err := z.Read(buf); n != 0 || err != io.EOF {
		return errArchive
	}
	if _, err := input.ReadByte(); err != io.EOF || receipt.Archive != "sha256:"+hex.EncodeToString(sum.Sum(nil)) {
		return errArchive
	}
	return nil
}
