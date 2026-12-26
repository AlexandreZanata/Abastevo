package portalgen

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testDeployment = "1010101010101010101010101010101010101010"

func copyArchive(t *testing.T, primary, follower string) {
	t.Helper()
	dst := filepath.Join(follower, "follower")
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"release.tar.gz", "receipt.json"} {
		body, err := os.ReadFile(filepath.Join(primary, "follower", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPortalArchiveTakeover(t *testing.T) {
	primary, follower := releaseRoot(t), releaseRoot(t)
	old := promoteFixture(t, releaseCandidate(t, "First release"), primary)
	if _, err := PackArchive(primary, testDeployment); err != nil {
		t.Fatal(err)
	}
	if _, err := Withdraw(WithdrawOptions{RootDir: primary, SiteURL: "https://portal.example"}); err != nil {
		t.Fatal(err)
	}
	current := promoteFixture(t, releaseCandidate(t, "Current release"), primary)
	start := time.Now()
	report, err := PackArchive(primary, testDeployment)
	if err != nil {
		t.Fatal(err)
	}
	packed := time.Since(start)
	path := filepath.Join(primary, "follower", "release.tar.gz")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := PackArchive(primary, testDeployment)
	after, statErr := os.Stat(path)
	if err != nil || again != report || statErr != nil || !os.SameFile(before, after) {
		t.Fatalf("unchanged release was repacked: %v %v", err, statErr)
	}
	start = time.Now()
	copyArchive(t, primary, follower)
	copied := time.Since(start)
	start = time.Now()
	if err := RestoreArchive(follower, primary, testDeployment); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	got := currentFixture(t, follower)
	if got.ContentSHA256 != current.Current {
		t.Fatalf("current = %s", got.ContentSHA256)
	}
	saved, ok := LoadReleaseState(follower)
	retired, found := findRelease(saved, old.Current)
	if !ok || !found || !retired.Withdrawn || saved.Previous != "" {
		t.Fatal("withdrawal lost or nonexistent previous advertised")
	}
	if err := RestoreArchive(follower, primary, testDeployment); err == nil {
		t.Fatal("restore must never replace a served root")
	}
	t.Logf("portal archive drill: files=%d raw=%d compressed=%d pack=%s copy=%s activate=%s",
		got.Files, got.Bytes, before.Size(), packed, copied, elapsed)
}

func TestPortalArchiveFences(t *testing.T) {
	primary := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Portal"), primary)
	if _, err := PackArchive(primary, testDeployment); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing-authority", "bad-deployment", "truncated", "wrong-digest", "extra-stream", "changed-receipt", "busy", "local-tombstone"} {
		t.Run(name, func(t *testing.T) {
			follower := releaseRoot(t)
			copyArchive(t, primary, follower)
			witness, deployment := primary, testDeployment
			path := filepath.Join(follower, "follower", "release.tar.gz")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "missing-authority":
				witness = ""
			case "bad-deployment":
				deployment = strings.Repeat("a", 40)
			case "truncated":
				raw = raw[:len(raw)/2]
			case "wrong-digest":
				raw[len(raw)-1] ^= 1
			case "extra-stream":
				raw = bytes.Repeat(raw, 2)
				rewriteReceipt(t, follower, raw)
			case "changed-receipt":
				rewriteReceipt(t, follower, []byte("not these bytes"))
			case "busy":
				unlock, err := lockRelease(follower)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			case "local-tombstone":
				state, _ := LoadReleaseState(primary)
				state.Current = ""
				state.Releases[0].Withdrawn = true
				if err := writeReleaseState(follower, state); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := RestoreArchive(follower, witness, deployment); err == nil {
				t.Fatal("accepted unsafe archive")
			}
			if _, err := os.Lstat(filepath.Join(follower, ReleasePointer)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("served an unsafe copy")
			}
		})
	}
	follower := releaseRoot(t)
	copyArchive(t, primary, follower)
	if _, err := Withdraw(WithdrawOptions{RootDir: primary, SiteURL: "https://portal.example"}); err != nil {
		t.Fatal(err)
	}
	if err := RestoreArchive(follower, primary, testDeployment); err == nil {
		t.Fatal("withdrawn page became available")
	}
	promoteFixture(t, releaseCandidate(t, "Another release"), primary)
	if err := RestoreArchive(follower, primary, testDeployment); err == nil {
		t.Fatal("stale copy accepted")
	}
}

func rewriteReceipt(t *testing.T, root string, compressed []byte) {
	t.Helper()
	name := filepath.Join(root, "follower", "receipt.json")
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var receipt map[string]any
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	receipt["archive_sha256"] = digestBytes(compressed)
	receipt["bytes"] = len(compressed)
	raw, err = json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPortalArchiveRevocationBeforePointer(t *testing.T) {
	primary, follower := releaseRoot(t), releaseRoot(t)
	snapshot := writeFixture(t)
	writeOfficialFixture(t, snapshot)
	out := filepath.Join(t.TempDir(), "artifact")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out}); err != nil {
		t.Fatal(err)
	}
	state := promoteFixture(t, out, primary)
	if _, err := PackArchive(primary, testDeployment); err != nil {
		t.Fatal(err)
	}
	copyArchive(t, primary, follower)
	state = recordRevocation(state, state.Releases[0], withdrawalRevoked, state.UpdatedAt)
	if err := writeReleaseState(primary, state); err != nil {
		t.Fatal(err)
	}
	if err := RestoreArchive(follower, primary, testDeployment); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatalf("revoked source still active before switch: %v", err)
	}
	if _, err := PackArchive(primary, testDeployment); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatalf("revoked source packed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(primary, archiveFolder, archiveFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revoked archive retained")
	}
}

func TestPortalArchiveRejectsUntrustedMembers(t *testing.T) {
	primary := releaseRoot(t)
	promoteFixture(t, releaseCandidate(t, "Portal package"), primary)
	if _, err := PackArchive(primary, testDeployment); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link", "different-path", "different-bytes", "missing-file", "duplicate-file"} {
		t.Run(name, func(t *testing.T) {
			follower := releaseRoot(t)
			copyArchive(t, primary, follower)
			path := filepath.Join(follower, archiveFolder, archiveFile)
			compressed, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			z, err := gzip.NewReader(bytes.NewReader(compressed))
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			src := tar.NewReader(z)
			var body bytes.Buffer
			out := gzip.NewWriter(&body)
			dst := tar.NewWriter(out)
			for i := 0; ; i++ {
				h, err := src.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				raw, err := io.ReadAll(src)
				if err != nil {
					t.Fatal(err)
				}
				if i == 1 {
					switch name {
					case "link":
						h.Typeflag, h.Linkname, h.Size, raw = tar.TypeSymlink, "elsewhere", 0, nil
					case "different-path":
						h.Name = "../other.html"
					case "different-bytes":
						raw[0] ^= 1
					case "missing-file":
						continue
					}
				}
				times := 1
				if i == 1 && name == "duplicate-file" {
					times++
				}
				for range times {
					if err := dst.WriteHeader(h); err != nil {
						t.Fatal(err)
					}
					if _, err := dst.Write(raw); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := dst.Close(); err != nil {
				t.Fatal(err)
			}
			if err := out.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			rewriteReceipt(t, follower, body.Bytes())
			if err := RestoreArchive(follower, primary, testDeployment); err == nil {
				t.Fatal("accepted a changed release")
			}
			if _, err := os.Lstat(filepath.Join(follower, ReleasePointer)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published a changed release")
			}
		})
	}
}
