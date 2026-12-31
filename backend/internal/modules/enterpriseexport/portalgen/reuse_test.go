package portalgen

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

func TestPartialBuildMatchesFullIncludingPublicationTime(t *testing.T) {
	root := t.TempDir()
	build := func(snapshot string, reuse *PageReuse, landing string) (string, Result) {
		t.Helper()
		out := filepath.Join(t.TempDir(), "out")
		then := time.Now()
		r, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Reuse: reuse, LandingURL: landing})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		if reuse != nil {
			n = reuse.Reused
		}
		t.Logf("pages=%d reused=%d elapsed=%v", r.Pages, n, time.Since(then))
		return out, r
	}
	first := &PageReuse{}
	dir, r := build(writeFixture(t), first, "")
	prev := releasePath(root, r.ContentSHA256)
	if err := os.MkdirAll(filepath.Dir(prev), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, prev); err != nil {
		t.Fatal(err)
	}
	if len(first.Index) == 0 {
		t.Fatal("no page inputs")
	}
	snapshot := writeFixtureWith(t, func(stations *[]enterpriseexport.Station, _ *[]enterpriseexport.Price) {
		for i := range *stations {
			if (*stations)[i].State == "MG" {
				(*stations)[i].DisplayName = "Updated station"
			}
		}
	})
	for _, name := range []string{"analytics-v1.json", "manifest.json"} {
		path := filepath.Join(snapshot, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		raw = bytes.ReplaceAll(raw, []byte("sha256:fixture"), []byte("sha256:other"))
		raw = bytes.ReplaceAll(raw, []byte("2026-10-24T12:00:00Z"), []byte("2026-10-24T17:39:00Z"))
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, full := build(snapshot, nil, "")
	cache := func() *PageReuse { return &PageReuse{Root: root, Content: r.ContentSHA256, Previous: first.Index} }
	incremental := cache()
	partial, got := build(snapshot, incremental, "")
	if incremental.Reused == 0 || incremental.Reused >= got.Pages || !reflect.DeepEqual(got, full) {
		t.Fatal("partial differs", got, full, incremental.Reused)
	}
	if !strings.Contains(readPortal(t, partial, "postos/"+stA+"/index.html"), "17:39") {
		t.Fatal("old publication date")
	}
	// An altered source, including a symlink, must be a miss.
	path := filepath.Join(prev, "postos", stA, "index.html")
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	damaged := cache()
	if _, candidate := build(snapshot, damaged, ""); !reflect.DeepEqual(candidate, full) || damaged.Reused >= incremental.Reused {
		t.Fatal("damaged page reused")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", path); err != nil {
		t.Fatal(err)
	}
	if _, candidate := build(snapshot, cache(), ""); !reflect.DeepEqual(candidate, full) {
		t.Fatal("symlink reused")
	}
	changed := cache()
	build(snapshot, changed, "https://example.test")
	if changed.Reused != 0 {
		t.Fatal("reused under different chrome")
	}
}

func TestPublicationYieldsToAPIPressureAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opts := Options{Context: ctx, Pressure: func() bool { cancel(); return true }}
	if err := opts.yieldPage(64); err == nil {
		t.Fatal("wait ignored cancellation")
	}
}

func TestPageReuseTracksMarketDestinations(t *testing.T) {
	root := t.TempDir()
	opts := Options{
		SnapshotDir: writeSEOFixture(t), SiteURL: seoSite, LandingURL: seoSite,
		Indexable: true, MarketRoutes: map[string]string{"MT": "/mercado/mt/"},
	}
	build := func(cache *PageReuse) Result {
		t.Helper()
		opts.Reuse = cache
		opts.OutputDir = filepath.Join(t.TempDir(), "out")
		result, err := Generate(opts)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := &PageReuse{}
	before := build(first)
	prev := releasePath(root, before.ContentSHA256)
	if err := os.MkdirAll(filepath.Dir(prev), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(opts.OutputDir, prev); err != nil {
		t.Fatal(err)
	}
	cache := func() *PageReuse {
		return &PageReuse{Root: root, Content: before.ContentSHA256, Previous: first.Index}
	}
	same := cache()
	if got := build(same); same.Reused == 0 || !reflect.DeepEqual(got, before) {
		t.Fatal("unchanged market destinations must allow identical page reuse")
	}
	opts.MarketRoutes["5107925"] = "/mercado/mt/sorriso/"
	changed := cache()
	regional := build(changed)
	if !strings.Contains(readPortal(t, opts.OutputDir, "precos/mt/sorriso/index.html"), `href="/mercado/mt/sorriso/"`) {
		t.Fatal("missing new city link")
	}
	full := build(nil)
	if changed.Reused != 0 || before.ContentSHA256 == full.ContentSHA256 ||
		full.PriceRoutes["5107925"] != "/precos/mt/sorriso/" || !reflect.DeepEqual(regional, full) {
		t.Fatal("market destination change did not produce the full artifact")
	}
}
