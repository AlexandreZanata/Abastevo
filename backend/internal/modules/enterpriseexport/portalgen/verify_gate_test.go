package portalgen

import (
	"bytes"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// privateCopy copies an artifact with its own files, not links.
func privateCopy(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "artifact")
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		return copyFileBytes(path, filepath.Join(dst, rel))
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// Verify is the publication gate. Each case breaks one rule of an otherwise
// valid artifact and lists it correctly in the manifest, so dropping the rule
// from the scan makes its case fail.
func TestVerifyRefusesEachDefect(t *testing.T) {
	t.Parallel()
	snapshot := writeFixture(t)
	writeOfficialFixture(t, snapshot)
	script := filepath.Join(t.TempDir(), "search.js")
	if err := os.WriteFile(script, []byte("globalThis.__search=1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "base")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: base, Indexable: true, SiteURL: "https://portal.example", SearchScriptPath: script}); err != nil {
		t.Fatal(err)
	}
	limits := VerifyOptions{SiteURL: "https://portal.example"}
	if _, err := Verify(base, limits); err != nil {
		t.Fatal(err)
	}
	small := limits
	small.MaxShardGzipBytes = 1
	if _, err := Verify(base, small); err == nil || !strings.Contains(err.Error(), "search shard gzip budget exceeded") {
		t.Fatalf("shard budget = %v", err)
	}
	noise := make([]byte, 300<<10)
	rand.New(rand.NewSource(1)).Read(noise)
	for i := range noise {
		noise[i] = 'A' + noise[i]%26 // Letters: no digits, quotes or tags.
	}
	const page = "consultar/index.html"
	station := "postos/" + stA + "/index.html"
	record := "fiscalizacao/registro/" + officialRecordID("f1") + "/index.html"
	shard := "dados/busca/" + fixtureSearchRelease(t, base) + "/SP.json"
	insert := func(html string) func([]byte) []byte {
		return func(body []byte) []byte {
			return bytes.Replace(body, []byte("</main>"), []byte(html+"</main>"), 1)
		}
	}
	swap := func(old, new string) func([]byte) []byte {
		return func(body []byte) []byte {
			if !bytes.Contains(body, []byte(old)) {
				t.Errorf("fixture page has no %q", old)
			}
			return bytes.ReplaceAll(body, []byte(old), []byte(new))
		}
	}
	whole := func(text string) func([]byte) []byte {
		return func([]byte) []byte { return []byte(text) }
	}
	for _, tc := range []struct {
		name, path string
		edit       func([]byte) []byte
		want       string
	}{
		{"CPF in a page", page, insert("<p>123.456.789-09</p>"), "CPF-shaped value in consultar/index.html"},
		{"CPF in a CSV", "dados/fixture/estacoes.csv", func(b []byte) []byte { return append(b, "12345678909\n"...) }, "CPF-shaped value"},
		{"CPF in a script", "assets/js", func(b []byte) []byte { return append(b, "//12345678909\n"...) }, "CPF-shaped value"},
		{"foreign script", page, insert(`<script src="https://x.example/a.js"></script>`), "unexpected script element"},
		{"event handler", page, insert(`<img src="/favicon.ico" onerror="x()">`), "unsafe HTML attribute"},
		{"script URL", page, insert(`<a href="javascript:x()">x</a>`), "unsafe HTML attribute"},
		{"private key", shard, func(b []byte) []byte { return bytes.Replace(b, []byte("{"), []byte(`{"email":"x",`), 1) }, `private JSON key "email"`},
		{"private key in JSON lines", "dados/extra.jsonl", whole("{\"a\":1}\n{\"b\":[{\"phone\":1}]}\n"), `private JSON key "phone"`},
		{"broken JSON", "dados/extra.json", whole(`{"a":`), "invalid JSON artifact"},
		{"two JSON documents", "dados/extra.json", whole(`{} {}`), "trailing JSON artifact"},
		{"broken link", page, insert(`<a href="/missing/">x</a>`), "broken link /missing/ in consultar/index.html"},
		{"broken image", station, insert(`<img alt="" src="/missing.css">`), "broken link /missing.css"},
		{"page too large", station, insert("<p>" + string(noise) + "</p>"), "HTML gzip budget exceeded by " + station},
		{"script too large", "assets/js", func(b []byte) []byte { return append(b, noise...) }, "JavaScript gzip budget exceeded"},
		{"no robots rule", page, swap(`<meta name="robots"`, `<meta name="other"`), "page lacks robots meta"},
		{"unknown robots rule", record, swap(`content="noindex,follow"`, `content="all"`), "unexpected robots value"},
		{"indexable official record", record, swap(`content="noindex,follow"`, `content="`+robotsIndexable+`"`), "indexable official record"},
		{"broken structured data", station, swap(`<script type="application/ld+json">{`, `<script type="application/ld+json">[`), "invalid JSON-LD"},
		{"offer in structured data", station, swap(`<script type="application/ld+json">{`, `<script type="application/ld+json">{"offers":1,`), `JSON-LD "offers"`},
		{"other canonical", station, swap(`<link rel="canonical" href="https://portal.example/postos/`, `<link rel="canonical" href="https://portal.example/outros/`), "reciprocal hreflang"},
		{"asset without its hash", "assets/css", func(b []byte) []byte { return append(b, "/**/"...) }, "asset hash prefix mismatch"},
		{"official limit missing", record, swap("não é certidão negativa", "é certidão"), "lacks negative-certificate limit"},
		{"official association missing", record, swap("Vinculado a posto", "Posto"), "lacks association state"},
		{"official record that the source does not count", "fiscalizacao/registro/" + strings.Repeat("a", 24) + "/index.html", whole(readPortal(t, base, record)), "official page census mismatch"},
		{"official association doubled", record, insert("<p>Vínculo ambíguo</p>"), "contradictory official association"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := privateCopy(t, base)
			path := filepath.Join(dir, filepath.FromSlash(tc.path))
			if kind, ok := strings.CutPrefix(tc.path, "assets/"); ok {
				found, err := filepath.Glob(filepath.Join(dir, "assets", "portal.*."+kind))
				if err != nil || len(found) != 1 {
					t.Fatalf("%s assets = %v %v", kind, found, err)
				}
				path = found[0]
			}
			body, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			changed := tc.edit(bytes.Clone(body))
			if bytes.Equal(changed, body) {
				t.Fatal("the case changes nothing")
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, changed, 0o600); err != nil {
				t.Fatal(err)
			}
			refreshPortalManifest(t, dir)
			if _, err := Verify(dir, limits); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Verify = %v, want %q", err, tc.want)
			}
		})
	}
}

// Defects between the manifest and the disk.
func TestVerifyRefusesFilesThatDifferFromTheManifest(t *testing.T) {
	t.Parallel()
	base := releaseCandidate(t, "Posto Alfa")
	const page = "consultar/index.html"
	for _, tc := range []struct {
		name string
		edit func(dir, path string) error
		want string
	}{
		{"other bytes of the same size", func(_, path string) error {
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(path, bytes.Replace(body, []byte("<p"), []byte("<b"), 1), 0o600)
		}, "hash mismatch " + page},
		{"other size", func(_, path string) error { return os.WriteFile(path, []byte("cut"), 0o600) }, "size mismatch " + page},
		{"missing", func(_, path string) error { return os.Remove(path) }, page},
		{"readable by others", func(_, path string) error { return os.Chmod(path, 0o644) }, page},
		{"link", func(dir, path string) error {
			if err := os.Remove(path); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(dir, "404.html"), path)
		}, "portalcheck:"},
		{"unlisted", func(dir, _ string) error { return os.WriteFile(filepath.Join(dir, "extra.html"), []byte("x"), 0o600) }, "unexpected artifact files"},
		{"unlisted instead of a listed one", func(dir, path string) error { return os.Rename(path, filepath.Join(dir, "extra.html")) }, "portalcheck:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := privateCopy(t, base)
			if err := tc.edit(dir, filepath.Join(dir, filepath.FromSlash(page))); err != nil {
				t.Fatal(err)
			}
			if _, err := Verify(dir, VerifyOptions{SiteURL: "https://portal.example"}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Verify = %v, want %q", err, tc.want)
			}
		})
	}
}
