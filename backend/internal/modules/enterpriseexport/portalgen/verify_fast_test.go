package portalgen

import (
	"bytes"
	"compress/gzip"
	"context"
	"html/template"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The fast scanners must agree exactly with the regular expressions they
// replace on the hot verification path; the expressions stay as oracles.
func TestContainsCPFShapedMatchesRegexOracle(t *testing.T) {
	t.Parallel()
	cases := []string{
		"", "12345678909", "a12345678909", "12345678909b", " 12345678909 ", "x 123.456.789-09.",
		"1.123.456.789-09", "123.456.789-091", "1234567890", "123456789012", "é12345678909é",
		"R$ 12345678909,00", "\xff12345678909\xff", "123.456.789-0", "00000000000", "abc 123.456.789-09",
		"12345678909" + "a", "-12345678909-", "04218406000104", "1234567890 12345678909",
		"123456789-09", "x 123456789-09.", "1123456789-09", "123456789-091", "123456789-0", "123456789--09", "a123456789-09",
	}
	rng := rand.New(rand.NewSource(7))
	alphabet := []byte("0123456789.-aZ é\xff")
	for i := 0; i < 20000; i++ {
		n := rng.Intn(40)
		b := make([]byte, n)
		for j := range b {
			b[j] = alphabet[rng.Intn(len(alphabet))]
		}
		cases = append(cases, string(b))
	}
	for _, c := range cases {
		if got, want := containsCPFShaped([]byte(c)), cpfTextPattern.Match([]byte(c)); got != want {
			t.Fatalf("containsCPFShaped(%q) = %v, regex = %v", c, got, want)
		}
	}
}

// The portal refuses the same shape that the names lose (B-BR-017).
func TestContainsCPFShapedFollowsTheSharedExamples(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../../../contracts/testdata/privacy/cpf-shape-v1.psv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")[1:]
	if len(rows) < 25 {
		t.Fatalf("%d examples", len(rows))
	}
	for _, row := range rows {
		cells := strings.Split(row, "|")
		if got := containsCPFShaped([]byte(cells[0])); got != (cells[0] != cells[1]) {
			t.Errorf("%s: containsCPFShaped(%q) = %v", cells[2], cells[0], got)
		}
	}
}

func TestCheckHTMLPrivacyPrefilterKeepsVerdicts(t *testing.T) {
	t.Parallel()
	cases := []string{
		`<p>ok</p>`,
		`<script type="module" src="/assets/portal.0123abcd.js" defer>`,
		`<script src="/x.js">`,
		`<SCRIPT src="/x.js">`,
		`<img src=x OnError =alert(1)>`,
		`<img src=x onerror=alert(1)>`,
		`<p>onerror is a word</p>`,
		`<a href=" JavaScript:alert(1)">`,
		`<a href="javascript:alert(1)">`,
		`<p>javascript: text</p>`,
	}
	for _, c := range cases {
		got := checkHTMLPrivacy([]byte(c)) == nil
		want := checkHTMLPrivacyRegex([]byte(c)) == nil
		if got != want {
			t.Fatalf("checkHTMLPrivacy(%q) ok=%v, regex ok=%v", c, got, want)
		}
	}
}

func checkHTMLPrivacyRegex(body []byte) error {
	for _, tag := range rawScriptTag.FindAll(body, -1) {
		if !allowedScript.Match(tag) {
			return errUnsafeForTest
		}
	}
	if unsafeAttribute.Match(body) || unsafeURL.Match(body) {
		return errUnsafeForTest
	}
	return nil
}

var errUnsafeForTest = bytes.ErrTooLarge

func TestHasHreflangMatchesRegexOracle(t *testing.T) {
	t.Parallel()
	for _, head := range []string{
		"", `<link rel="canonical" href="/a/">`, `<link rel="alternate" hreflang="es" href="/es/a/">`,
		`<LINK HREFLANG = "es">`, "<link\nhreFlang\t=\"es\">", `<link data-hreflang="es">`, `<meta content="hreflang">`,
		` hreflang`, `hreflang=`, "\u00a0hreflang=", ` hreflan\xffg=`, `hreflang x hreflang=`,
	} {
		if got, want := hasHreflang([]byte(head)), hreflangAttr.MatchString(head); got != want {
			t.Errorf("hasHreflang(%q) = %v, regex = %v", head, got, want)
		}
	}
}

// The memory of a national build is the size of its pages: they share one buffer.
func TestWritePageReusesItsBuffer(t *testing.T) {
	const size = 1 << 20
	g := &generator{
		opts: Options{MaxPages: 1 << 20, MaxBytes: 1 << 40}, outDir: t.TempDir(), files: map[string]FileDigest{},
		tmpl: template.Must(template.New("large").Parse(strings.Repeat("a", size))),
	}
	template.Must(g.tmpl.New("small").Parse("b"))
	write := func() {
		for _, name := range []string{"large", "small"} {
			if err := g.writePage(name+"/index.html", name, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	write()
	small, err := os.ReadFile(filepath.Join(g.outDir, "small", "index.html"))
	if err != nil || string(small) != "b" || g.files["small/index.html"].SHA256 != digestBytes([]byte("b")) {
		t.Fatalf("a page after a larger one holds %d bytes, %v", len(small), err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	write()
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > size/2 {
		t.Errorf("a written page took %d bytes of new memory", used)
	}
}

func TestGzipSizerMatchesFreshWriter(t *testing.T) {
	t.Parallel()
	sizer := newGzipSizer()
	for _, body := range [][]byte{nil, []byte("a"), bytes.Repeat([]byte("<p>posto</p>"), 5000), []byte("\x00\xff\x10")} {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		_, _ = w.Write(body)
		_ = w.Close()
		got, err := sizer.size(body)
		if err != nil || got != int64(buf.Len()) {
			t.Fatalf("gzip size = %d, %v; want %d", got, err, buf.Len())
		}
	}
}

// htmlReference is the expression that nextHTMLReference replaces.
var htmlReference = regexp.MustCompile(`(?:href|src)="([^"]+)"`)

func TestNextHTMLReferenceMatchesRegexOracle(t *testing.T) {
	t.Parallel()
	compare := func(body []byte) {
		t.Helper()
		var want, got []string
		for _, match := range htmlReference.FindAllSubmatch(body, -1) {
			want = append(want, string(match[1]))
		}
		for rest := body; ; {
			value, next, ok := nextHTMLReference(rest)
			if !ok {
				break
			}
			got, rest = append(got, string(value)), next
		}
		if !slices.Equal(got, want) {
			t.Fatalf("references of %q = %q, regex = %q", body, got, want)
		}
	}
	for _, c := range []string{
		``, `="`, `href="`, `href="/a`, `href=""`, `href="" src="/b"`, `href="""src="/c"`, `data-href="/d"`, `HREF="/e"`,
		`href='/f'`, `href = "/g"`, `<a href="/h" class="x"><img src="/i">`, `srchref="/j"`, "href=\"/k\nl\"", "src=\"\xff\"", `alt="href="/m"`, `href="a"href="b"`,
	} {
		compare([]byte(c))
	}
	pieces := []string{"href", "src", `="`, `"`, "=", "/a/", " ", "<a ", ">", "x", "\xff", "é", "hrefsrc", "\n"}
	rng := rand.New(rand.NewSource(11))
	for range 100000 {
		var body []byte
		for range rng.Intn(16) {
			body = append(body, pieces[rng.Intn(len(pieces))]...)
		}
		compare(body)
	}
}

func TestGzipBoundIsNeverExceeded(t *testing.T) {
	t.Parallel()
	sizer := newGzipSizer()
	noise := make([]byte, 1<<20)
	rand.New(rand.NewSource(3)).Read(noise)
	for n := 0; n <= len(noise); n = n*5/4 + 1 {
		got, err := sizer.size(noise[:n])
		if err != nil || got > gzipBound(n) {
			t.Fatalf("gzip of %d random bytes = %d %v, bound %d", n, got, err, gzipBound(n))
		}
	}
}

// Skipping the compression of small files must not change what is reported.
func TestVerifyReportsTheLargestCompressedSizes(t *testing.T) {
	t.Parallel()
	artifact := releaseCandidateWithJS(t, "Posto Alfa", "globalThis.__search=1;\n")
	got, err := Verify(artifact, VerifyOptions{SiteURL: "https://portal.example"})
	if err != nil {
		t.Fatal(err)
	}
	largest := map[string]int64{}
	files, err := walkArtifact(context.Background(), artifact)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		body, err := os.ReadFile(filepath.Join(artifact, filepath.FromSlash(file.path)))
		if err != nil {
			t.Fatal(err)
		}
		size, err := gzipSize(body)
		if err != nil {
			t.Fatal(err)
		}
		kind := filepath.Ext(file.path)
		if strings.HasPrefix(file.path, "dados/busca/") {
			kind = "shard"
		}
		largest[kind] = max(largest[kind], size)
	}
	if got.LargestHTMLGzipBytes != largest[".html"] || got.LargestScriptGzipBytes != largest[".js"] ||
		got.LargestCSSGzipBytes != largest[".css"] || got.LargestShardGzipBytes != largest["shard"] {
		t.Fatalf("reported %+v, compressed %v", got, largest)
	}
}
