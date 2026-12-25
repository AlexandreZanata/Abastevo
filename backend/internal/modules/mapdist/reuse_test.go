package mapdist

import (
	"crypto/ed25519"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// servedPackage serves one distribution and counts how many times a complete
// package is read to calculate its digest after the start.
func servedPackage(t *testing.T) (get func(header ...string) *httptest.ResponseRecorder, path string, reads *atomic.Int64) {
	t.Helper()
	dist, _, _, _ := testDistribution(t)
	reads = &atomic.Int64{}
	calculate := dist.digest
	dist.digest = func(r io.Reader) (string, error) {
		reads.Add(1)
		return calculate(r)
	}
	router := chi.NewRouter()
	Handler{Dist: dist}.RegisterRoutes(router)
	get = func(header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/map/packages/brazil-parana-east", nil)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	return get, dist.Files["brazil-parana-east"], reads
}

// rewrite replaces the bytes of a package and names the time of the change, so
// the tests do not depend on the precision of the file system clock.
func rewrite(t *testing.T, path, content string, changed time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, changed, changed); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnchangedPackageIsNotHashedAgain(t *testing.T) {
	get, _, reads := servedPackage(t)
	first := get()
	if first.Code != http.StatusOK || first.Body.String() != "fake-mwm-package-bytes" {
		t.Fatalf("package: %d %q", first.Code, first.Body)
	}
	for _, request := range []struct {
		header []string
		status int
		body   string
	}{
		{nil, http.StatusOK, "fake-mwm-package-bytes"},
		{[]string{"If-None-Match", first.Header().Get("ETag")}, http.StatusNotModified, ""},
		{[]string{"Range", "bytes=0-0"}, http.StatusPartialContent, "f"},
	} {
		if w := get(request.header...); w.Code != request.status || w.Body.String() != request.body {
			t.Errorf("%v: %d %q, want %d %q", request.header, w.Code, w.Body, request.status, request.body)
		}
	}
	if n := reads.Load(); n != 0 {
		t.Fatalf("four requests hashed the package %d times; the start had already verified it", n)
	}
}

func TestAChangedPackageIsHashedOnceAndRefused(t *testing.T) {
	get, path, reads := servedPackage(t)
	changed := time.Now().Add(time.Hour)
	rewrite(t, path, "FAKE-mwm-package-bytes", changed)
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			if w := get(); w.Code != http.StatusConflict {
				t.Errorf("changed package: %d, want 409", w.Code)
			}
		})
	}
	readers.Wait()
	if n := reads.Load(); n != 1 {
		t.Fatalf("one change was hashed %d times", n)
	}
	// The signed bytes are back: the next reader gets them.
	rewrite(t, path, "fake-mwm-package-bytes", changed.Add(time.Hour))
	for range 2 {
		if w := get(); w.Code != http.StatusOK || w.Body.String() != "fake-mwm-package-bytes" {
			t.Fatalf("restored package: %d %q", w.Code, w.Body)
		}
	}
	if n := reads.Load(); n != 2 {
		t.Fatalf("two changes were hashed %d times", n)
	}
}

// A copy with the size and the time of the verified file is another file.
func TestAReplacedPackageFileIsHashedAgain(t *testing.T) {
	get, path, reads := servedPackage(t)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	copied := path + ".next"
	rewrite(t, copied, "FAKE-mwm-package-bytes", info.ModTime())
	if err := os.Rename(copied, path); err != nil {
		t.Fatal(err)
	}
	if w := get(); w.Code != http.StatusConflict || reads.Load() != 1 {
		t.Fatalf("replaced file: %d after %d hashes", w.Code, reads.Load())
	}
}

func TestADigestFailureIsNotRemembered(t *testing.T) {
	dist, _, _, _ := testDistribution(t)
	path := dist.Files["brazil-parana-east"]
	rewrite(t, path, "fake-mwm-package-bytes", time.Now().Add(time.Hour))
	calculate := dist.digest
	failures := 1
	dist.digest = func(r io.Reader) (string, error) {
		if failures > 0 {
			failures--
			return "", io.ErrUnexpectedEOF
		}
		return calculate(r)
	}
	router := chi.NewRouter()
	Handler{Dist: dist}.RegisterRoutes(router)
	for _, want := range []int{http.StatusInternalServerError, http.StatusOK} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/map/packages/brazil-parana-east", nil))
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
	}
}

func TestAPackageIsNeverALink(t *testing.T) {
	dist, publicKey, _, dir := testDistribution(t)
	path := dist.Files["brazil-parana-east"]
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.mwm")
	if err := os.Rename(path, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, map[string]ed25519.PublicKey{"test-key": publicKey}); err == nil {
		t.Error("a link was accepted as a package at the start")
	}
	router := chi.NewRouter()
	Handler{Dist: dist}.RegisterRoutes(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/map/packages/brazil-parana-east", nil))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("a link was served: %d", w.Code)
	}
}
