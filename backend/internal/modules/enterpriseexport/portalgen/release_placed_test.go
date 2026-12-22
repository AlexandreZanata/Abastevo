package portalgen

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const placedPage = "consultar/index.html"

// placeWith promotes over a live release while the hook replaces the placement
// of one page. It returns the error and proves that the live release stayed.
func placeWith(t *testing.T, place func(src, dst string) error) error {
	t.Helper()
	root := releaseRoot(t)
	live := promoteFixture(t, releaseCandidate(t, "Posto Alfa"), root).Current
	artifact := releaseCandidate(t, "Posto Alfa Revisado")
	copyFileHook = func(src, dst string) error {
		if strings.HasSuffix(filepath.ToSlash(dst), placedPage) {
			return place(src, dst)
		}
		return copyFile(src, dst)
	}
	defer func() { copyFileHook = copyFile }()
	_, err := Promote(PromoteOptions{ArtifactDir: artifact, RootDir: root, SiteURL: "https://portal.example"})
	if err != nil && currentFixture(t, root).ContentSHA256 != live {
		t.Fatal("a refused promotion changed the live release")
	}
	return err
}

// sameSizeEdit changes one byte and nothing else that a stat shows, except
// the modification time.
func sameSizeEdit(path string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, bytes.Replace(body, []byte("<p"), []byte("<b"), 1), 0o600)
}

// Placing a release by hard links adds no bytes, so nothing is read again:
// here a second read of the page would fail.
func TestPromoteReadsALinkedArtifactOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files without permission bits")
	}
	var placed string
	err := placeWith(t, func(src, dst string) error {
		if err := copyFile(src, dst); err != nil {
			return err
		}
		placed = dst
		return os.Chmod(dst, 0)
	})
	if err != nil {
		t.Fatalf("a linked page was read again: %v", err)
	}
	if placed == "" {
		t.Fatal("the page was not placed")
	}
}

func TestPromoteRefusesAPlacedReleaseThatDiffers(t *testing.T) {
	for name, place := range map[string]func(src, dst string) error{
		"linked page edited later": func(src, dst string) error {
			if err := copyFile(src, dst); err != nil {
				return err
			}
			return sameSizeEdit(dst)
		},
		"linked page cut": func(src, dst string) error {
			if err := copyFile(src, dst); err != nil {
				return err
			}
			return os.Truncate(dst, 10)
		},
		"page missing": func(string, string) error { return nil },
		"page readable by others": func(src, dst string) error {
			if err := copyFile(src, dst); err != nil {
				return err
			}
			return os.Chmod(dst, 0o644)
		},
		"unlisted page": func(src, dst string) error {
			if err := os.WriteFile(filepath.Join(filepath.Dir(dst), "extra.html"), []byte("x"), 0o600); err != nil {
				return err
			}
			return copyFile(src, dst)
		},
		// A copy has its own bytes, so every byte is read again. The restored
		// time proves that the hash finds the edit.
		"copied page edited": func(src, dst string) error {
			if err := copyFileBytes(src, dst); err != nil {
				return err
			}
			info, err := os.Stat(src)
			if err != nil {
				return err
			}
			if err := sameSizeEdit(dst); err != nil {
				return err
			}
			return os.Chtimes(dst, info.ModTime(), info.ModTime())
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := placeWith(t, place)
			if err == nil || !strings.Contains(err.Error(), "copied artifact verification") {
				t.Fatalf("Promote = %v, want a refusal of the placed release", err)
			}
			if errors.Is(err, ErrReleaseCandidate) {
				t.Fatal("the candidate was blamed for its copy")
			}
		})
	}
}

func TestPlacedReleaseHasExactlyTheScannedFiles(t *testing.T) {
	t.Parallel()
	artifact := releaseCandidate(t, "Posto Alfa")
	opts := PromoteOptions{SiteURL: "https://portal.example", Context: context.Background()}
	verified, _, scanned, err := verifyOne(artifact, VerifyOptions{SiteURL: opts.SiteURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPlaced(opts, artifact, verified.ContentSHA256, scanned); err != nil {
		t.Fatal(err)
	}
	last := scanned[len(scanned)-1]
	last.path += "x"
	for name, files := range map[string][]artifactFile{
		"last file missing":     append(slices.Clone(scanned), last),
		"file added at the end": scanned[:len(scanned)-1],
	} {
		if err := verifyPlaced(opts, artifact, verified.ContentSHA256, files); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := verifyPlaced(opts, artifact, "sha256:"+strings.Repeat("0", 64), scanned); err == nil {
		t.Error("another manifest: accepted")
	}
}
