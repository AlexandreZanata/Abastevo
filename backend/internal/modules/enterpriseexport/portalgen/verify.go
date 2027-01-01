package portalgen

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const (
	MaxSitemapURLs       = 50_000
	MaxSitemapBytes      = int64(50 << 20)
	DefaultMaxHTMLGzip   = int64(100 << 10)
	DefaultMaxScriptGzip = int64(100 << 10)
	// DefaultMaxShardGzip fits the largest real regional shard measured on
	// staging 2026-10-26 (SP, 8,381 stations, 461,000 gzip bytes); UUIDs
	// and CNPJs dominate and do not compress. ESP-10's 250 KiB came from
	// synthetic names.
	DefaultMaxShardGzip = int64(512 << 10)
	// DefaultMaxFilesMargin covers non-page files: assets, downloads and
	// the national search index (4,087 prefix + 5,503 city shards measured
	// on the real 2026-10-26 build).
	DefaultMaxFilesMargin = 20_000
)

var (
	forbiddenJSONKeys = map[string]bool{
		"cpf": true, "password": true, "passwd": true, "secret": true,
		"token": true, "access_token": true, "refresh_token": true,
		"authorization": true, "latitude": true, "longitude": true,
		"coordinates": true, "lat": true, "lon": true, "email": true,
		"phone": true, "owner_id": true, "account_id": true,
		"internal_notes": true, "unlabelled_field": true,
		"history_revision_id": true, "paid_text": true, "paid_minor": true,
		"department": true,
	}
	allowedExtensions = map[string]bool{
		".html": true, ".css": true, ".js": true, ".json": true,
		".jsonl": true, ".csv": true, ".txt": true, ".xml": true,
	}
	searchStationKeys = map[string]bool{
		"i": true, "n": true, "ln": true, "s": true, "a": true, "c": true, "m": true,
		"mn": true, "u": true, "st": true, "sl": true, "p": true, "f": true,
	}
	searchPrefixKey       = regexp.MustCompile(`^(n-[a-z0-9]{3}|c-[0-9a-z]{3})$`)
	municipalityCodeShape = regexp.MustCompile(`^[0-9]{7}$`)
	fiscalRecordIDShape   = regexp.MustCompile(`^[0-9a-f]{24}$`)
	cpfTextPattern        = regexp.MustCompile(`(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}\.[0-9]{3}\.[0-9]{3}-[0-9]{2})([^0-9A-Za-z]|$)`)
	rawScriptTag          = regexp.MustCompile(`<script\b[^>]*>`)
	allowedScript         = regexp.MustCompile(`^(?:<script type="module" src="/assets/portal\.[0-9a-f]{8}\.js" defer>|<script type="module" src="/assets/(?:language-picker\.0a6803bb|navigation\.04319bdd)\.js">|<script type="application/ld\+json">)$`)
	unsafeAttribute       = regexp.MustCompile(`(?i)<[^>]*\sonerror\s*=`)
	unsafeURL             = regexp.MustCompile(`(?i)(?:href|src)="\s*javascript:`)
	assetRef              = regexp.MustCompile(`(?:href|src)="(/assets/[^"]+)"`)
	metaRobots            = regexp.MustCompile(`<meta name="robots" content="([^"]+)">`)
	canonicalLink         = regexp.MustCompile(`<link rel="canonical" href="([^"]+)">`)
	historyPagePath       = regexp.MustCompile(`^precos/([a-z0-9-]+)/historico/(?:[a-z]{2}/)?index\.html$`)
	observedWeeksMark     = regexp.MustCompile(`data-observed-weeks="([0-9]+)"`)
	shaPrefixName         = regexp.MustCompile(`^portal\.([0-9a-f]{8})\.(css|js)$`)
)

// LandingRoutes are the same-origin landing pages and files a portal page may link
// root-relatively when the landing shares the portal origin. Any other
// root-relative link must resolve to an artifact file.
var LandingRoutes = map[string]bool{
	forumScreen: true,
	"/assets/art/check-scene-320w.6e3aa11c.webp": true, "/assets/art/check-scene-640w.4b352fbf.webp": true,
	"/assets/art/consult-scene-320w.b69b6813.webp": true, "/assets/art/consult-scene-640w.84bfa461.webp": true,
	"/mercado/pro/": true, "/assets/art/ai-pump-384w.5bfb52fc.webp": true,
	"/assets/fonts/manrope-latin-wght.a30ddcd3.woff2":       true,
	"/assets/fonts/source-sans-3-latin-wght.19143dca.woff2": true,
	"/assets/language-picker.0b779891.css":                  true, "/assets/language-picker.0a6803bb.js": true,
	"/assets/navigation.20813bbe.css": true, "/assets/navigation.04319bdd.js": true,
	"/favicon.ico": true,
	"/assets/art/invite-map-930w.a13d62ce.webp":  true,
	"/assets/art/guide-pumps-480w.bdc1b4e4.webp": true, "/assets/art/guide-pumps-789w.4fb88e58.webp": true,
	"/assets/brand/abastevo-logo.svg": true, "/assets/brand/abastevo-wordmark.svg": true,
	"/assets/brand/favicon.svg": true, "/assets/brand/favicon-dark.svg": true,
	"/": true, "/en/": true, "/es/": true, "/en/guides/": true, "/es/guias/": true, "/en/tools/": true, "/es/herramientas/": true,
	"/en/about/": true, "/es/sobre/": true, "/en/editorial-policy/": true, "/es/politica-editorial/": true, "/como-usar/": true, "/guias/": true, "/privacidade/": true,
	"/en/how-to/": true, "/es/como-usar/": true, "/en/privacy/": true, "/es/privacidad/": true,
	"/en/delete-account/": true, "/es/eliminar-cuenta/": true, "/en/terms/": true, "/es/terminos/": true,
	"/revendas/": true, "/ia/": true, "/en/ai/": true, "/es/ia/": true, "/excluir-conta/": true, "/termos/": true, "/sobre/": true, "/politica-editorial/": true,
	"/pesquisa-com-ia/":          true,
	"/guias/etanol-ou-gasolina/": true, "/guias/como-ler-precos/": true, "/guias/pesquisa-anp/": true,
	"/guias/combustivel-adulterado/": true, "/guias/como-calcular-consumo-medio/": true,
	"/guias/como-e-formado-o-preco-da-gasolina/": true, "/guias/como-economizar-combustivel/": true,
	"/guias/diesel-s10-ou-s500/": true, "/guias/direitos-do-consumidor-no-posto/": true,
	"/guias/gasolina-comum-ou-aditivada/": true, "/guias/gnv-compensa/": true,
	"/guias/icms-sobre-combustiveis/": true, "/guias/precos-diferentes-entre-cidades/": true,
	"/ferramentas/": true, "/ferramentas/etanol-ou-gasolina/": true, "/ferramentas/custo-de-viagem/": true,
	"/ferramentas/consumo-medio/": true, "/ferramentas/custo-por-km/": true, "/ferramentas/encher-o-tanque/": true,
}

type VerifyOptions struct {
	SiteURL            string
	CompareDir         string
	MaxFiles           int
	MaxBytes           int64
	MaxHTMLGzipBytes   int64
	MaxScriptGzipBytes int64
	MaxShardGzipBytes  int64
	// OfficialOnly requires an official-only artifact (fiscalizacao pages,
	// metodologia and 404 only) and refuses any price, station, search,
	// insight or download route.
	OfficialOnly bool
	// Context optionally ends the check between two files.
	Context context.Context
}

type VerifyResult struct {
	Pages                  int
	Files                  int
	Bytes                  int64
	ContentSHA256          string
	SitemapURLs            int
	LargestHTMLGzipBytes   int64
	LargestScriptGzipBytes int64
	LargestShardGzipBytes  int64
	LargestCSSGzipBytes    int64
	InitialViewGzipBytes   int64
}

// Verify checks one complete portal artifact against its manifest, public-field
// allowlists, content-addressed assets, sitemap, compression/file/byte budgets
// and optional second build. It never writes to the artifact.
func Verify(dir string, opts VerifyOptions) (VerifyResult, error) {
	first, firstManifest, _, err := verifyOne(dir, opts)
	if err != nil {
		return VerifyResult{}, err
	}
	if opts.CompareDir == "" {
		return first, nil
	}
	compareOpts := opts
	compareOpts.CompareDir = ""
	second, secondManifest, _, err := verifyOne(opts.CompareDir, compareOpts)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("portalcheck: compare artifact: %w", err)
	}
	if first.ContentSHA256 != second.ContentSHA256 || first.Pages != second.Pages || first.Files != second.Files || first.Bytes != second.Bytes {
		return VerifyResult{}, fmt.Errorf("portalcheck: builds differ in manifest/counts")
	}
	if err := compareFileDigests(firstManifest.Files, secondManifest.Files); err != nil {
		return VerifyResult{}, err
	}
	return first, nil
}

// verifyOne reads every file once, in manifest order: the bytes that match the
// digest are the bytes that every content check sees. The returned files say
// what was read, so a promotion can recognise the same inodes afterwards.
func verifyOne(dir string, opts VerifyOptions) (VerifyResult, Manifest, []artifactFile, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: artifact directory unavailable")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: artifact directory is not private")
	}
	manifestPath := filepath.Join(dir, "portal-manifest.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Mode().Perm()&0o077 != 0 {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: portal manifest unavailable")
	}
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: portal manifest unavailable")
	}
	decoder := json.NewDecoder(bytes.NewReader(rawManifest))
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: invalid portal manifest")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: trailing portal manifest data")
	}
	if manifest.SchemaVersion != SchemaVersion || manifest.InputContentSHA256 == "" ||
		manifest.MetricsVersion != analytics.MetricsVersion || manifest.Pages <= 0 ||
		len(manifest.Files) == 0 || !validSHA256Prefix(manifest.ContentSHA256) {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: invalid portal manifest fields")
	}
	if opts.OfficialOnly != manifest.OfficialOnly {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: official-only mode mismatch")
	}
	if _, err := time.Parse(time.RFC3339, manifest.PublishedAt); err != nil {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: invalid publication time")
	}
	if err := checkOfficialPin(manifest.OfficialRecords); err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	contentSHA256, err := manifestContentDigest(manifest)
	if err != nil || contentSHA256 != manifest.ContentSHA256 {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: portal manifest digest mismatch")
	}

	files := make(map[string]FileDigest, len(manifest.Files))
	previous := ""
	pageCount := 0
	totalBytes := int64(len(rawManifest))
	for _, digest := range manifest.Files {
		if err := safeRelPath(digest.Path); err != nil || !allowedExtensions[strings.ToLower(filepath.Ext(digest.Path))] {
			return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: invalid file path")
		}
		if digest.Path <= previous {
			return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: manifest files are not sorted/unique")
		}
		previous = digest.Path
		if !validSHA256Prefix(digest.SHA256) || digest.Bytes < 0 {
			return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: invalid file digest")
		}
		files[digest.Path] = digest
		totalBytes += digest.Bytes
		if strings.HasSuffix(digest.Path, ".html") {
			pageCount++
		}
	}
	maxFiles := opts.MaxFiles
	if maxFiles <= 0 {
		maxFiles = manifest.Pages + DefaultMaxFilesMargin
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if manifest.Pages > defaultMaxPages || len(files)+1 > maxFiles || totalBytes > maxBytes {
		return VerifyResult{}, Manifest{}, nil, &BudgetError{Msg: "portalcheck: file/byte/page budget exceeded"}
	}
	if pageCount != manifest.Pages {
		return VerifyResult{}, Manifest{}, nil, fmt.Errorf("portalcheck: page count mismatch")
	}
	onDisk, err := walkArtifact(opts.Context, dir)
	if err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	if err := checkFileCensus(onDisk, manifest.Files); err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	scan, err := newContentScan(files, manifest, opts)
	if err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	buffer := make([]byte, 1<<20) // Larger files get their own.
	for _, digest := range manifest.Files {
		if err := stopped(opts.Context); err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
		body, err := readArtifactFile(filepath.Join(dir, filepath.FromSlash(digest.Path)), digest, buffer)
		if err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
		if err := scan.check(digest, body); err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
	}
	if err := checkStableDownloads(dir, files, manifest, strings.TrimRight(opts.SiteURL, "/")); err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	if opts.OfficialOnly {
		if err := checkOfficialOnlyScope(files); err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
	} else {
		if err := checkSearchArtifacts(dir, files); err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
		if err := checkDownloadArtifacts(dir, files); err != nil {
			return VerifyResult{}, Manifest{}, nil, err
		}
	}
	result, err := scan.finish(dir)
	if err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	if err := checkOfficialCensus(files, manifest.OfficialRecords); err != nil {
		return VerifyResult{}, Manifest{}, nil, err
	}
	result.Pages = manifest.Pages
	result.Files = len(files) + 1
	result.Bytes = totalBytes
	result.ContentSHA256 = manifest.ContentSHA256
	return result, manifest, onDisk, nil
}

// artifactFile is one regular file found on disk.
type artifactFile struct {
	path  string
	size  int64
	mtime int64
	// inode is empty where the platform does not report one.
	inode fileInode
}

type fileInode struct{ device, number uint64 }

func walkArtifact(ctx context.Context, dir string) ([]artifactFile, error) {
	var out []artifactFile
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := stopped(ctx); err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("portalcheck: symlink in artifact")
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("portalcheck: non-regular artifact file")
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if err := safeRelPath(rel); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("portalcheck: artifact file is not private: %s", rel)
		}
		file := artifactFile{path: rel, size: info.Size(), mtime: info.ModTime().UnixNano()}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			file.inode = fileInode{device: uint64(stat.Dev), number: uint64(stat.Ino)}
		}
		out = append(out, file)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, err
}

// checkFileCensus requires the disk to hold the listed files, the manifest and
// nothing else. Both lists are sorted by path.
func checkFileCensus(onDisk []artifactFile, listed []FileDigest) error {
	next := 0
	for _, file := range onDisk {
		if file.path == "portal-manifest.json" {
			continue
		}
		if next == len(listed) || file.path < listed[next].Path {
			return fmt.Errorf("portalcheck: unexpected artifact files: %s", file.path)
		}
		if file.path != listed[next].Path {
			break
		}
		if file.size != listed[next].Bytes {
			return fmt.Errorf("portalcheck: size mismatch %s", file.path)
		}
		next++
	}
	if next != len(listed) {
		return fmt.Errorf("portalcheck: missing/unsafe file %s", listed[next].Path)
	}
	return nil
}

// readArtifactFile returns the file's bytes once they match the digest. They
// may lie in buffer, so they are only valid until the next call.
func readArtifactFile(path string, digest FileDigest, buffer []byte) ([]byte, error) {
	// One spare byte shows a file that grew.
	need := digest.Bytes + 1
	if int64(len(buffer)) < need {
		buffer = make([]byte, need)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("portalcheck: unreadable file %s", digest.Path)
	}
	defer file.Close()
	n, err := io.ReadFull(file, buffer[:need])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("portalcheck: unreadable file %s", digest.Path)
	}
	if int64(n) != digest.Bytes {
		return nil, fmt.Errorf("portalcheck: size mismatch %s", digest.Path)
	}
	body := buffer[:n]
	sum := sha256.Sum256(body)
	if "sha256:"+hex.EncodeToString(sum[:]) != digest.SHA256 {
		return nil, fmt.Errorf("portalcheck: hash mismatch %s", digest.Path)
	}
	return body, nil
}

// officialOnlyAllowed matches every file family the official-only slice may
// contain: fiscalizacao pages, metodologia, 404, shared content-addressed
// assets, robots, sitemap and the manifest. Anything else — including export
// CSV/JSONL, price/station/search/download routes and unexpected roots — is
// refused even when correctly listed and hashed in the manifest.
var officialOnlyAllowed = []*regexp.Regexp{
	regexp.MustCompile(`^fiscalizacao/(index\.html|pagina/[0-9]+/index\.html|registro/[0-9a-f]{24}/index\.html)$`),
	regexp.MustCompile(`^(metodologia/index\.html|404\.html|robots\.txt|sitemap\.xml|portal-manifest\.json)$`),
	sitemapChildPath,
	regexp.MustCompile(`^assets/portal\.[0-9a-f]{8}\.(css|js)$`),
}

// checkOfficialOnlyScope enforces the exact official-only file allowlist.
func checkOfficialOnlyScope(files map[string]FileDigest) error {
	for path := range files {
		allowed := false
		for _, pattern := range officialOnlyAllowed {
			if pattern.MatchString(path) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("portalcheck: official-only artifact contains %s", path)
		}
		lower := strings.ToLower(path)
		if strings.HasSuffix(lower, ".csv") || strings.HasSuffix(lower, ".jsonl") {
			return fmt.Errorf("portalcheck: official-only artifact contains export data %s", path)
		}
		if strings.Contains(lower, "official-records") {
			return fmt.Errorf("portalcheck: official-only artifact contains export manifest %s", path)
		}
	}
	return nil
}

func safeRelPath(path string) error {
	if path == "" || filepath.IsAbs(path) || filepath.Clean(path) != path ||
		strings.Contains(path, "\\") || strings.Contains(path, "\x00") ||
		path == ".." || strings.HasPrefix(path, "../") ||
		strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return errors.New("portalcheck: unsafe path")
	}
	return nil
}

func validSHA256Prefix(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != 71 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}

func compareFileDigests(left, right []FileDigest) error {
	if len(left) != len(right) {
		return fmt.Errorf("portalcheck: build file sets differ")
	}
	for i := range left {
		if left[i] != right[i] {
			return fmt.Errorf("portalcheck: build file digest differs")
		}
	}
	return nil
}

func checkPrivacy(path string, body []byte) error {
	if containsCPFShaped(body) {
		return fmt.Errorf("portalcheck: CPF-shaped value in %s", path)
	}
	switch {
	case strings.HasSuffix(path, ".html"):
		return checkHTMLPrivacy(body)
	case strings.HasSuffix(path, ".json"), strings.HasSuffix(path, ".jsonl"):
		return checkJSONKeys(body, strings.HasSuffix(path, ".jsonl"))
	}
	return nil
}

// checkHTMLPrivacy runs each expression only when its literal core is
// present (a necessary condition), so the verdict equals the plain regex
// scan while clean pages skip the backtracking matchers.
func checkHTMLPrivacy(body []byte) error {
	if bytes.Contains(body, []byte("<script")) {
		for _, tag := range rawScriptTag.FindAll(body, -1) {
			if !allowedScript.Match(tag) {
				return fmt.Errorf("portalcheck: unexpected script element")
			}
		}
	}
	if (containsFoldASCII(body, "onerror") && unsafeAttribute.Match(body)) ||
		(containsFoldASCII(body, "javascript:") && unsafeURL.Match(body)) {
		return fmt.Errorf("portalcheck: unsafe HTML attribute")
	}
	return nil
}

// containsFoldASCII reports whether body contains the lowercase ASCII
// needle under ASCII case folding, the folding (?i) applies to it.
func containsFoldASCII(body []byte, needle string) bool {
	first, upper := needle[0], needle[0]-'a'+'A'
	for i := 0; i+len(needle) <= len(body); i++ {
		if body[i] != first && body[i] != upper {
			continue
		}
		j := 1
		for ; j < len(needle); j++ {
			c := body[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != needle[j] {
				break
			}
		}
		if j == len(needle) {
			return true
		}
	}
	return false
}

// containsCPFShaped is the linear equivalent of cpfTextPattern: a standalone
// run of exactly 11 digits, NNNNNNNNN-NN or NNN.NNN.NNN-NN, bounded by the text
// edges or a byte that is not an ASCII letter or digit.
func containsCPFShaped(body []byte) bool {
	for i := 0; i < len(body); i++ {
		if !isASCIIDigit(body[i]) || (i > 0 && isASCIIAlnum(body[i-1])) {
			continue
		}
		if cpfShapeAt(body, i, "ddddddddddd") || cpfShapeAt(body, i, "ddddddddd-dd") || cpfShapeAt(body, i, "ddd.ddd.ddd-dd") {
			return true
		}
	}
	return false
}

func cpfShapeAt(body []byte, start int, shape string) bool {
	end := start + len(shape)
	if end > len(body) || (end < len(body) && isASCIIAlnum(body[end])) {
		return false
	}
	for k := 0; k < len(shape); k++ {
		c := body[start+k]
		if shape[k] == 'd' {
			if !isASCIIDigit(c) {
				return false
			}
		} else if c != shape[k] {
			return false
		}
	}
	return true
}

func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

func isASCIIAlnum(c byte) bool {
	return isASCIIDigit(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func checkJSONKeys(body []byte, jsonl bool) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if jsonl {
		scanner := bufio.NewScanner(bytes.NewReader(body))
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			var value any
			lineDecoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
			lineDecoder.UseNumber()
			if err := lineDecoder.Decode(&value); err != nil {
				return fmt.Errorf("portalcheck: invalid JSONL")
			}
			if err := checkJSONValue(value); err != nil {
				return err
			}
		}
		return scanner.Err()
	}
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("portalcheck: invalid JSON artifact")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("portalcheck: trailing JSON artifact")
	}
	return checkJSONValue(value)
}

func checkJSONValue(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if forbiddenJSONKeys[key] {
				return fmt.Errorf("portalcheck: private JSON key %q", key)
			}
			if err := checkJSONValue(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range typed {
			if err := checkJSONValue(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkSearchArtifacts(dir string, files map[string]FileDigest) error {
	release := ""
	shards := 0
	for path := range files {
		if !strings.HasPrefix(path, "dados/busca/") || !strings.HasSuffix(path, ".json") {
			continue
		}
		parts := strings.Split(path, "/")
		if searchPartPath.MatchString(path) {
			continue
		}
		if len(parts) == 5 || (len(parts) == 4 && (parts[3] == "indice.json" || parts[3] == "fiscalizacao.json")) {
			continue // v2 index families, checked by checkSearchIndexes
		}
		if len(parts) != 4 || parts[3] == "all.json" || parts[3] == "nacional.json" {
			return fmt.Errorf("portalcheck: invalid search shard path")
		}
		body, err := readSearchDocument(dir, path, files, nil)
		if err != nil {
			return fmt.Errorf("portalcheck: unreadable search shard: %w", err)
		}
		var decoded struct {
			Schema   string            `json:"schema"`
			Release  string            `json:"release"`
			UF       string            `json:"uf"`
			Count    int               `json:"count"`
			Stations []json.RawMessage `json:"stations"`
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&decoded); err != nil {
			return fmt.Errorf("portalcheck: invalid search shard")
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			return fmt.Errorf("portalcheck: trailing search shard data")
		}
		if decoded.Schema != SearchSchema || decoded.Release != parts[2] || decoded.UF != strings.TrimSuffix(parts[3], ".json") || decoded.Count != len(decoded.Stations) {
			return fmt.Errorf("portalcheck: search shard identity mismatch")
		}
		if release == "" {
			release = decoded.Release
		} else if release != decoded.Release {
			return fmt.Errorf("portalcheck: mixed search release")
		}
		for _, raw := range decoded.Stations {
			if err := checkSearchStationRow(raw); err != nil {
				return err
			}
		}
		shards++
	}
	if shards == 0 {
		return fmt.Errorf("portalcheck: no search shards")
	}
	consultar, err := os.ReadFile(filepath.Join(dir, "consultar", "index.html"))
	if err != nil {
		return fmt.Errorf("portalcheck: consultar page unavailable")
	}
	if !bytes.Contains(consultar, []byte(`data-release="`+release+`"`)) || !bytes.Contains(consultar, []byte(`data-shard-base="/dados/busca/"`)) {
		return fmt.Errorf("portalcheck: search release reference mismatch")
	}
	return checkSearchIndexes(dir, files, release)
}

func checkSearchStationRow(raw json.RawMessage) error {
	var row map[string]json.RawMessage
	if err := json.Unmarshal(raw, &row); err != nil {
		return fmt.Errorf("portalcheck: invalid search row")
	}
	for key := range row {
		if !searchStationKeys[key] {
			return fmt.Errorf("portalcheck: search row key %q not allowed", key)
		}
	}
	for _, required := range []string{"i", "n", "s"} {
		if len(row[required]) == 0 {
			return fmt.Errorf("portalcheck: search row missing %s", required)
		}
	}
	var id, name, searchName, cnpj, uf string
	if err := json.Unmarshal(row["i"], &id); err != nil || !isUUID(id) {
		return fmt.Errorf("portalcheck: invalid search station id")
	}
	if err := json.Unmarshal(row["n"], &name); err != nil || strings.TrimSpace(name) == "" {
		return fmt.Errorf("portalcheck: invalid search station name")
	}
	if err := json.Unmarshal(row["s"], &searchName); err != nil || strings.TrimSpace(searchName) == "" {
		return fmt.Errorf("portalcheck: invalid search station key")
	}
	if raw, ok := row["a"]; ok {
		var address string
		if err := json.Unmarshal(raw, &address); err != nil || !validSearchAddress(address) {
			return fmt.Errorf("portalcheck: invalid search address line")
		}
	}
	if raw, ok := row["c"]; ok {
		if err := json.Unmarshal(raw, &cnpj); err != nil {
			return fmt.Errorf("portalcheck: invalid search CNPJ")
		}
		if cnpj != "" {
			parsed, err := kernel.ParseCNPJ(cnpj)
			if err != nil || parsed.Normalized() != cnpj {
				return fmt.Errorf("portalcheck: invalid search CNPJ")
			}
		}
	}
	if raw, ok := row["u"]; ok {
		if err := json.Unmarshal(raw, &uf); err != nil || (uf != "" && uf != "sem-uf" && !isUF(uf)) {
			return fmt.Errorf("portalcheck: invalid search UF")
		}
	}
	return nil
}

func checkDownloadArtifacts(dir string, files map[string]FileDigest) error {
	release := ""
	found := 0
	for path := range files {
		if !strings.HasPrefix(path, "dados/") || strings.HasPrefix(path, "dados/busca/") || !strings.HasSuffix(path, "/manifest.json") {
			continue
		}
		found++
		parts := strings.Split(path, "/")
		if len(parts) != 3 {
			return fmt.Errorf("portalcheck: invalid download manifest path")
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil {
			return fmt.Errorf("portalcheck: unreadable download manifest")
		}
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal(body, &decoded); err != nil {
			return fmt.Errorf("portalcheck: invalid download manifest")
		}
		for _, key := range []string{"schema", "input_content_sha256", "release", "period", "published_at", "attribution", "notes", "files"} {
			if len(decoded[key]) == 0 {
				return fmt.Errorf("portalcheck: download manifest missing %s", key)
			}
		}
		if len(decoded) != 8 {
			return fmt.Errorf("portalcheck: unexpected download manifest key")
		}
		var releaseValue string
		if err := json.Unmarshal(decoded["release"], &releaseValue); err != nil || releaseValue != parts[1] {
			return fmt.Errorf("portalcheck: download release mismatch")
		}
		if release == "" {
			release = releaseValue
		} else if release != releaseValue {
			return fmt.Errorf("portalcheck: mixed download release")
		}
		var schema string
		if err := json.Unmarshal(decoded["schema"], &schema); err != nil || (schema != DownloadsSchema && schema != frequencySchema) {
			return fmt.Errorf("portalcheck: unknown download schema")
		}
		names := []string{"estacoes.csv", "precos.csv", "resumos.csv"}
		_, included := files["dados/"+releaseValue+"/"+frequencyFile]
		if included != (schema == frequencySchema) {
			return fmt.Errorf("portalcheck: inconsistent gasoline history download")
		}
		if included {
			names = append(names, frequencyFile)
		}
		var entries []downloadEntry
		if err := json.Unmarshal(decoded["files"], &entries); err != nil || len(entries) != len(names) {
			return fmt.Errorf("portalcheck: invalid download file census")
		}
		byName := map[string]downloadEntry{}
		for _, entry := range entries {
			byName[entry.Name] = entry
		}
		for _, name := range names {
			filePath := "dados/" + releaseValue + "/" + name
			digest, ok := files[filePath]
			if !ok {
				return fmt.Errorf("portalcheck: download file %s missing", name)
			}
			entry, ok := byName[name]
			if !ok || entry.SHA256 != digest.SHA256 || entry.Bytes != digest.Bytes {
				return fmt.Errorf("portalcheck: download manifest digest mismatch")
			}
			if err := checkDownloadCSV(dir, filePath, entry); err != nil {
				return err
			}
		}
	}
	if found != 1 {
		return fmt.Errorf("portalcheck: expected one download manifest")
	}
	return nil
}

func checkDownloadCSV(dir, path string, entry downloadEntry) error {
	body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		return fmt.Errorf("portalcheck: unreadable download CSV")
	}
	reader := csv.NewReader(bytes.NewReader(body))
	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("portalcheck: invalid download CSV")
	}
	expected := map[string][]string{
		frequencyFile:  frequencyColumns,
		"estacoes.csv": {"station_id", "display_name", "cnpj", "municipality_code", "municipality_name", "state", "operation_status", "location_quality", "address_street", "address_number", "address_district", "address_postal_code", "latest_fuel_count"},
		"precos.csv":   {"station_id", "display_name", "cnpj", "state", "municipality_code", "fuel", "unit", "condition", "amount_milli_brl", "amount_brl", "collected_on", "survey_start", "survey_end", "revision_id", "source_url", "source_checksum"},
		"resumos.csv":  {"revision_id", "survey_start", "survey_end", "geography_level", "geography_code", "fuel", "unit", "condition", "station_count", "source_observations", "min_milli_brl", "max_milli_brl", "spread_milli_brl", "method"},
	}
	want, ok := expected[entry.Name]
	if !ok || len(header) != len(want) {
		return fmt.Errorf("portalcheck: unexpected download CSV header")
	}
	for i := range want {
		if header[i] != want[i] {
			return fmt.Errorf("portalcheck: download CSV header field %q not allowed", header[i])
		}
	}
	reader.ReuseRecord = true
	n := 0
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("portalcheck: malformed download CSV")
		}
		if entry.Name == frequencyFile {
			count, err := strconv.Atoi(row[6])
			if err != nil || count < 0 || count > frequencyWeeks || row[5] != strconv.Itoa(frequencyWeeks) || !isUUID(row[0]) {
				return fmt.Errorf("portalcheck: invalid gasoline frequency row")
			}
		}
		n++
	}
	if n != entry.Rows || (entry.Name == frequencyFile && n == 0) {
		return fmt.Errorf("portalcheck: inconsistent download row count")
	}
	return nil
}

// contentScan applies the content rules to each file, given its verified
// bytes, and collects what the rules across files need.
type contentScan struct {
	market        map[string]string
	files         map[string]FileDigest
	official      *officialPin
	opts          VerifyOptions
	locales       map[string]portalLocale
	indexable     map[string]bool
	canonicals    map[string]string
	languagePages map[string]portalLanguagePage
	sitemapSeen   bool
	sizer         *gzipSizer
	result        VerifyResult
}

func newContentScan(files map[string]FileDigest, manifest Manifest, opts VerifyOptions) (*contentScan, error) {
	if opts.MaxHTMLGzipBytes <= 0 {
		opts.MaxHTMLGzipBytes = DefaultMaxHTMLGzip
	}
	if opts.MaxScriptGzipBytes <= 0 {
		opts.MaxScriptGzipBytes = DefaultMaxScriptGzip
	}
	if opts.MaxShardGzipBytes <= 0 {
		opts.MaxShardGzipBytes = DefaultMaxShardGzip
	}
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		return nil, err
	}
	market, err := marketDestinations(manifest.MarketRoutes)
	if err != nil {
		return nil, err
	}
	if manifest.OfficialOnly && len(market) > 0 {
		return nil, fmt.Errorf("portalcheck: market links in an official-only portal")
	}
	return &contentScan{
		market: market,
		files:  files, official: manifest.OfficialRecords, opts: opts, locales: locales,
		indexable: map[string]bool{}, canonicals: map[string]string{},
		languagePages: map[string]portalLanguagePage{}, sizer: newGzipSizer(),
	}, nil
}

// check must not keep body: the next file reuses it.
func (s *contentScan) check(digest FileDigest, body []byte) error {
	path := digest.Path
	if err := checkPrivacy(path, body); err != nil {
		return err
	}
	if err := s.checkKind(path, body); err != nil {
		return err
	}
	if strings.HasPrefix(path, "assets/") {
		return checkAssetName(digest)
	}
	return nil
}

func (s *contentScan) checkKind(path string, body []byte) error {
	switch {
	case path == priceRouteFile:
		return verifyPriceRoutes(body, s.files)
	case strings.HasSuffix(path, ".html"):
		if s.official != nil && isOfficialRecordPage(path) {
			if err := checkOfficialRecord(body, s.opts.OfficialOnly); err != nil {
				return err
			}
		}
		if err := s.budget(body, s.opts.MaxHTMLGzipBytes, &s.result.LargestHTMLGzipBytes, "HTML", path); err != nil {
			return err
		}
		return s.checkPage(path, body)
	case strings.HasSuffix(path, ".js"):
		return s.budget(body, s.opts.MaxScriptGzipBytes, &s.result.LargestScriptGzipBytes, "JavaScript", path)
	case strings.HasPrefix(path, "dados/busca/") && strings.HasSuffix(path, ".json"):
		return s.budget(body, s.opts.MaxShardGzipBytes, &s.result.LargestShardGzipBytes, "search shard", path)
	case strings.HasSuffix(path, ".css"):
		return s.budget(body, 0, &s.result.LargestCSSGzipBytes, "CSS", path)
	case path == "sitemap.xml" || strings.HasPrefix(path, "sitemaps/"):
		s.sitemapSeen = s.sitemapSeen || path == "sitemap.xml"
		if int64(len(body)) > MaxSitemapBytes {
			return &BudgetError{Msg: "portalcheck: sitemap bytes budget exceeded"}
		}
	}
	return nil
}

// budget holds the compressed size to limit (0: none) and tracks the largest.
func (s *contentScan) budget(body []byte, limit int64, largest *int64, kind, path string) error {
	if gzipBound(len(body)) <= *largest {
		return nil // Cannot exceed the largest one, which is within the limit.
	}
	compressed, err := s.sizer.size(body)
	if err != nil {
		return err
	}
	if limit > 0 && compressed > limit {
		return &BudgetError{Msg: fmt.Sprintf("portalcheck: %s gzip budget exceeded by %s", kind, path)}
	}
	*largest = max(*largest, compressed)
	return nil
}

func (s *contentScan) checkPage(path string, body []byte) error {
	robots := metaRobots.FindSubmatch(body)
	if len(robots) != 2 {
		return fmt.Errorf("portalcheck: page lacks robots meta")
	}
	switch string(robots[1]) {
	case robotsIndexable:
		s.indexable[path] = true
	case "noindex,follow", "noindex,nofollow":
	default:
		return fmt.Errorf("portalcheck: unexpected robots value")
	}
	if err := checkHistoryPage(path, body); err != nil {
		return err
	}
	if err := checkBulletinArchive(path, body); err != nil {
		return err
	}
	if err := checkStructuredData(path, body); err != nil {
		return err
	}
	if canonical := canonicalLink.FindSubmatch(body); len(canonical) == 2 {
		s.canonicals[path] = string(canonical[1])
	}
	route := "/" + strings.TrimSuffix(path, "index.html")
	languagePage, err := collectPortalLanguagePage(route, s.canonicals[path], s.indexable[path], body, s.locales)
	if err != nil {
		return err
	}
	// D-SEO-03 applies to record pages and pagination in every language.
	if s.indexable[path] && (strings.HasPrefix(languagePage.identity, "/fiscalizacao/registro/") ||
		strings.HasPrefix(languagePage.identity, "/fiscalizacao/pagina/")) {
		return fmt.Errorf("portalcheck: indexable official record or pagination %s", path)
	}
	if languagePage.identity != "" || len(languagePage.alternates) > 0 {
		s.languagePages[route] = languagePage
	}
	return checkHTMLReferences(s.files, path, body, s.market[path])
}

// finish checks the rules across files.
func (s *contentScan) finish(dir string) (VerifyResult, error) {
	result, files, opts, sizer := s.result, s.files, s.opts, s.sizer
	if err := checkPortalLanguagePages(s.languagePages, opts.SiteURL); err != nil {
		return VerifyResult{}, err
	}
	sitemapURLs, err := checkSitemap(dir, files, s.indexable, s.canonicals, s.sitemapSeen, opts.SiteURL, s.locales)
	if err != nil {
		return VerifyResult{}, err
	}
	result.SitemapURLs = sitemapURLs
	initialPage := filepath.Join(dir, "consultar", "index.html")
	initialMissing := "portalcheck: consultar page unavailable"
	if opts.OfficialOnly {
		initialPage = filepath.Join(dir, "fiscalizacao", "index.html")
		initialMissing = "portalcheck: fiscalizacao page unavailable"
	}
	initialBody, err := os.ReadFile(initialPage)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("%s", initialMissing)
	}
	initial, err := gzipSize(initialBody)
	if err != nil {
		return VerifyResult{}, err
	}
	for _, ref := range assetRef.FindAllSubmatch(initialBody, -1) {
		path, _, _ := strings.Cut(string(ref[1]), "?")
		if LandingRoutes[path] {
			continue // Landing files are served outside the portal artifact.
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(path, "/"))))
		if err != nil {
			return VerifyResult{}, fmt.Errorf("portalcheck: initial asset unavailable")
		}
		compressed, err := sizer.size(body)
		if err != nil {
			return VerifyResult{}, err
		}
		initial += compressed
	}
	result.InitialViewGzipBytes = initial
	return result, nil
}

// checkHistoryPage keeps a history page with too few shown weeks out of the
// index (B-BR-HIST-19).
func checkHistoryPage(path string, body []byte) error {
	match := historyPagePath.FindStringSubmatch(path)
	if match == nil || !isFuelSlug(match[1]) {
		return nil
	}
	weeks := observedWeeksMark.FindSubmatch(body)
	if len(weeks) != 2 {
		return fmt.Errorf("portalcheck: history page lacks its week count %s", path)
	}
	count, err := strconv.Atoi(string(weeks[1]))
	robots := metaRobots.FindSubmatch(body)
	if err != nil || len(robots) != 2 || (string(robots[1]) == robotsIndexable && count < historyIndexableWeeks) {
		return fmt.Errorf("portalcheck: indexable history below the data gate %s", path)
	}
	return nil
}

// checkStructuredData requires every JSON-LD block to be one valid JSON
// document without ratings or offers (B-BR-SEO-06).
func checkStructuredData(path string, body []byte) error {
	const open, closing = `<script type="application/ld+json">`, `</script>`
	for rest := body; ; {
		start := bytes.Index(rest, []byte(open))
		if start < 0 {
			return nil
		}
		rest = rest[start+len(open):]
		end := bytes.Index(rest, []byte(closing))
		if end < 0 || !json.Valid(rest[:end]) {
			return fmt.Errorf("portalcheck: invalid JSON-LD in %s", path)
		}
		block := rest[:end]
		for _, forbidden := range []string{`"aggregateRating"`, `"review"`, `"offers"`} {
			if bytes.Contains(block, []byte(forbidden)) {
				return fmt.Errorf("portalcheck: JSON-LD %s in %s", forbidden, path)
			}
		}
		rest = rest[end:]
	}
}

// gzipSizer measures default-level gzip sizes with one reused compressor
// and a counting sink: same bytes as a fresh gzip.Writer per body, without
// allocating the compressor state for every page.
type gzipSizer struct {
	count  byteCounter
	writer *gzip.Writer
}

// gzipBound is more than gzip ever needs for n bytes: incompressible data is
// stored in blocks of at least 16 KiB with 5 bytes each, plus the framing.
func gzipBound(n int) int64 { return int64(n) + int64(n)/1000 + 64 }

type byteCounter int64

func (c *byteCounter) Write(p []byte) (int, error) {
	*c += byteCounter(len(p))
	return len(p), nil
}

func gzipSize(body []byte) (int64, error) {
	return newGzipSizer().size(body)
}

func newGzipSizer() *gzipSizer {
	s := &gzipSizer{}
	s.writer = gzip.NewWriter(&s.count)
	return s
}

func (s *gzipSizer) size(body []byte) (int64, error) {
	s.count = 0
	s.writer.Reset(&s.count)
	if _, err := s.writer.Write(body); err != nil {
		return 0, err
	}
	if err := s.writer.Close(); err != nil {
		return 0, err
	}
	return int64(s.count), nil
}

// nextHTMLReference returns the next href="…" or src="…" value that is not
// empty, and the text behind it. It finds what the expression
// (?:href|src)="([^"]+)" finds, which took half of the whole verification.
func nextHTMLReference(body []byte) (value, rest []byte, ok bool) {
	for {
		at := bytes.Index(body, []byte(`="`))
		if at < 0 {
			return nil, nil, false
		}
		name := body[:at]
		body = body[at+2:]
		if !bytes.HasSuffix(name, []byte("href")) && !bytes.HasSuffix(name, []byte("src")) {
			continue
		}
		end := bytes.IndexByte(body, '"')
		if end < 0 {
			return nil, nil, false
		}
		if end > 0 {
			return body[:end], body[end+1:], true
		}
	}
}

func checkHTMLReferences(files map[string]FileDigest, path string, body []byte, market string) error {
	for {
		value, rest, ok := nextHTMLReference(body)
		if !ok {
			return nil
		}
		body = rest
		ref := strings.TrimSpace(string(value))
		if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "mailto:") || strings.HasPrefix(ref, "tel:") || strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
			continue
		}
		ref, _, _ = strings.Cut(ref, "#")
		ref, _, _ = strings.Cut(ref, "?")
		if !strings.HasPrefix(ref, "/") || ref == "/" {
			continue
		}
		target := strings.TrimPrefix(ref, "/")
		if strings.HasSuffix(target, "/") {
			target += "index.html"
		}
		if _, ok := files[target]; !ok && !isLandingRoute(ref) && ref != market {
			return fmt.Errorf("portalcheck: broken link %s in %s", ref, path)
		}
	}
}

// checkAssetName requires the start of the verified content hash in the name.
func checkAssetName(digest FileDigest) error {
	match := shaPrefixName.FindStringSubmatch(filepath.Base(digest.Path))
	if match == nil {
		return fmt.Errorf("portalcheck: asset is not content-addressed: %s", digest.Path)
	}
	if !strings.HasPrefix(digest.SHA256, "sha256:"+match[1]) {
		return fmt.Errorf("portalcheck: asset hash prefix mismatch: %s", digest.Path)
	}
	return nil
}

// checkSitemap verifies the sitemap index and every child sitemap: same
// origin, no duplicates, valid lastmod, size limits, every URL an indexable
// self-canonical artifact page, every indexable page listed, and no child
// file left unreferenced.
func checkSitemap(dir string, files map[string]FileDigest, indexable map[string]bool, canonicals map[string]string, sitemapSeen bool, siteURL string, locales map[string]portalLocale) (int, error) {
	robotsRaw, err := os.ReadFile(filepath.Join(dir, "robots.txt"))
	if err != nil {
		return 0, fmt.Errorf("portalcheck: robots.txt unavailable")
	}
	robots := string(robotsRaw)
	children := map[string]bool{}
	for path := range files {
		if strings.HasPrefix(path, "sitemaps/") {
			if !sitemapChildPath.MatchString(path) {
				return 0, fmt.Errorf("portalcheck: unexpected sitemap file %s", path)
			}
			children[path] = true
		}
	}
	if !sitemapSeen {
		if !strings.Contains(robots, "Disallow: /") || strings.Contains(robots, "Allow: /") {
			return 0, fmt.Errorf("portalcheck: noindex artifact lacks disallow robots")
		}
		if len(indexable) != 0 {
			return 0, fmt.Errorf("portalcheck: indexable page in noindex artifact")
		}
		if strings.Contains(robots, "Sitemap:") || len(children) != 0 {
			return 0, fmt.Errorf("portalcheck: sitemap declared without artifact")
		}
		return 0, nil
	}
	if !strings.Contains(robots, "Allow: /") || strings.Contains(robots, "Disallow: /") {
		return 0, fmt.Errorf("portalcheck: sitemap with disallow robots")
	}
	origin := ""
	if siteURL != "" {
		parsed, err := url.Parse(strings.TrimRight(siteURL, "/"))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
			return 0, fmt.Errorf("portalcheck: invalid expected site URL")
		}
		origin = parsed.Scheme + "://" + parsed.Host
	}
	sameOrigin := func(loc string) (*url.URL, error) {
		parsed, err := url.Parse(loc)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, fmt.Errorf("portalcheck: invalid sitemap URL")
		}
		current := parsed.Scheme + "://" + parsed.Host
		if origin == "" {
			origin = current
		} else if origin != current {
			return nil, fmt.Errorf("portalcheck: mixed sitemap origins")
		}
		return parsed, nil
	}
	validLastMod := func(value string) bool {
		if value == "" {
			return true
		}
		_, err := time.Parse("2006-01-02", value)
		return err == nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sitemap.xml"))
	if err != nil {
		return 0, fmt.Errorf("portalcheck: sitemap unavailable")
	}
	var index sitemapIndexDoc
	if err := xml.Unmarshal(raw, &index); err != nil || index.XMLNS != sitemapXMLNS {
		return 0, fmt.Errorf("portalcheck: invalid sitemap index")
	}
	if len(index.Sitemaps) == 0 || len(index.Sitemaps) > MaxSitemapURLs {
		return 0, fmt.Errorf("portalcheck: invalid sitemap index count")
	}
	seen := map[string]bool{}
	mapped := map[string]bool{}
	referenced := map[string]bool{}
	total := 0
	for _, ref := range index.Sitemaps {
		parsed, err := sameOrigin(ref.Loc)
		if err != nil {
			return 0, err
		}
		child := strings.TrimPrefix(parsed.Path, "/")
		if !children[child] || referenced[child] || !validLastMod(ref.LastMod) {
			return 0, fmt.Errorf("portalcheck: sitemap index entry has no child sitemap")
		}
		referenced[child] = true
		part := sitemapChildPath.FindStringSubmatch(child)
		language := part[2]
		if language == "" {
			language = defaultPortalLocale
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(child)))
		if err != nil {
			return 0, fmt.Errorf("portalcheck: child sitemap unavailable")
		}
		var set sitemapSet
		if err := xml.Unmarshal(body, &set); err != nil || set.XMLNS != sitemapXMLNS {
			return 0, fmt.Errorf("portalcheck: invalid sitemap")
		}
		if len(set.URLs) == 0 || len(set.URLs) > MaxSitemapURLs {
			return 0, fmt.Errorf("portalcheck: invalid sitemap URL count")
		}
		for _, entry := range set.URLs {
			parsed, err := sameOrigin(entry.Loc)
			if err != nil {
				return 0, err
			}
			if seen[entry.Loc] {
				return 0, fmt.Errorf("portalcheck: duplicate sitemap URL")
			}
			seen[entry.Loc] = true
			if !validLastMod(entry.LastMod) || (ref.LastMod != "" && entry.LastMod > ref.LastMod) {
				return 0, fmt.Errorf("portalcheck: invalid sitemap lastmod")
			}
			target := strings.TrimPrefix(parsed.Path, "/")
			if target == "" || strings.HasSuffix(target, "/") {
				target += "index.html"
			}
			if _, ok := files[target]; !ok || !strings.HasSuffix(target, ".html") {
				return 0, fmt.Errorf("portalcheck: sitemap URL has no artifact page")
			}
			if !indexable[target] {
				return 0, fmt.Errorf("portalcheck: sitemap lists a noindex page")
			}
			if err := checkSitemapPartition(parsed.Path, part[1], language, locales); err != nil {
				return 0, err
			}
			if canonicals[target] != entry.Loc {
				return 0, fmt.Errorf("portalcheck: sitemap URL is not self-canonical: %s", entry.Loc)
			}
			mapped[target] = true
		}
		total += len(set.URLs)
	}
	if len(referenced) != len(children) {
		return 0, fmt.Errorf("portalcheck: unreferenced child sitemap")
	}
	if !strings.Contains(robots, "Sitemap: "+origin+"/sitemap.xml") {
		return 0, fmt.Errorf("portalcheck: robots sitemap declaration mismatch")
	}
	for page := range indexable {
		if !mapped[page] {
			return 0, fmt.Errorf("portalcheck: indexable page absent from sitemap")
		}
	}
	return total, nil
}

func checkOfficialPin(pin *officialPin) error {
	if pin == nil {
		return nil
	}
	if pin.SchemaVersion != officialSchema || pin.PublicFieldPolicy != "fq-public-v1" || pin.Source != "sanctions" || pin.Stream != "sanction-v1" ||
		pin.Status != "published" || pin.ProvenanceState != "VERIFIED" ||
		pin.Rows <= 0 || pin.Counts.Accepted != pin.Rows ||
		pin.AssociationCensus.Total != pin.Rows ||
		pin.AssociationCensus.Total != pin.AssociationCensus.Linked+pin.AssociationCensus.Unmatched+pin.AssociationCensus.Ambiguous+pin.AssociationCensus.WrongBranch+pin.AssociationCensus.SuccessionReview ||
		pin.RevisionID == "" || pin.LeaseID == "" || !isHexString(pin.PayloadSHA256) ||
		!isHexString(pin.SourceChecksum) || pin.AssociationPolicy != "current-company-v1" ||
		pin.AssociationScope != "CURRENT_COMPANY_ONLY" || pin.AssociationDecisionDay == "" ||
		pin.SourceURL == "" || pin.SourcePeriod == "" {
		return fmt.Errorf("portalcheck: invalid official pin")
	}
	return nil
}

func isOfficialRecordPage(path string) bool {
	return strings.HasPrefix(path, "fiscalizacao/registro/") && strings.HasSuffix(path, "/index.html")
}

func checkOfficialCensus(files map[string]FileDigest, pin *officialPin) error {
	records := 0
	indexes := 0
	for path := range files {
		if isOfficialRecordPage(path) {
			records++
		}
		if path == "fiscalizacao/index.html" || (strings.HasPrefix(path, "fiscalizacao/pagina/") && strings.HasSuffix(path, "/index.html")) {
			indexes++
		}
	}
	if pin == nil {
		if records != 0 || indexes != 1 {
			return fmt.Errorf("portalcheck: official pages without pin")
		}
		return nil
	}
	expectedIndexes := (pin.Rows + officialPageSize - 1) / officialPageSize
	if records != pin.Rows || indexes != expectedIndexes {
		return fmt.Errorf("portalcheck: official page census mismatch")
	}
	return nil
}

func checkOfficialRecord(body []byte, officialOnly bool) error {
	if !bytes.Contains(body, []byte("não é certidão negativa")) {
		return fmt.Errorf("portalcheck: official page lacks negative-certificate limit")
	}
	linked := bytes.Contains(body, []byte("Vinculado a posto"))
	unlinked := bytes.Contains(body, []byte("Sem vínculo de posto")) || bytes.Contains(body, []byte("Vínculo ambíguo"))
	hasStationHref := bytes.Contains(body, []byte("href=\"/postos/"))
	if officialOnly && hasStationHref {
		return fmt.Errorf("portalcheck: official-only page links a station page")
	}
	switch {
	case linked && unlinked:
		return fmt.Errorf("portalcheck: contradictory official association")
	case linked:
		if !officialOnly && !hasStationHref {
			return fmt.Errorf("portalcheck: linked official page lacks station link")
		}
	case unlinked:
		if hasStationHref {
			return fmt.Errorf("portalcheck: unlinked official page has station link")
		}
	default:
		return fmt.Errorf("portalcheck: official page lacks association state")
	}
	return nil
}

func isHexString(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// checkSearchIndexes verifies the v2 search families of one release:
// indice.json, p/<key>.json, m/<code>.json, precos/<fuel>.json and the
// optional fiscalizacao.json. Every row is decoded strictly against its
// public key allowlist; identities must match their paths.
func checkSearchIndexes(dir string, files map[string]FileDigest, release string) error {
	if err := checkSearchParts(dir, files, release); err != nil {
		return err
	}
	prefix := "dados/busca/" + release + "/"
	var index searchIndex
	if err := decodeStrictFile(dir, prefix+"indice.json", &index); err != nil {
		return fmt.Errorf("portalcheck: search index: %w", err)
	}
	if index.Schema != SearchIndexSchema || index.Release != release || index.PrefixLength != searchPrefixLength {
		return fmt.Errorf("portalcheck: search index identity mismatch")
	}
	fuels := map[string]bool{}
	for _, fuel := range index.Fuels {
		fuels[fuel.Code] = true
	}
	cities := map[string]string{}
	for _, city := range index.Municipalities {
		if !municipalityCodeShape.MatchString(city.Code) || !isUF(city.UF) || strings.TrimSpace(city.Name) == "" || city.Stations < 1 {
			return fmt.Errorf("portalcheck: invalid search municipality")
		}
		cities[city.Code] = city.UF
	}
	seenCities, seenFuels, fiscal := 0, 0, false
	for path := range files {
		if !strings.HasPrefix(path, prefix) || path == prefix+"indice.json" || searchPartPath.MatchString(path) {
			continue
		}
		rel := strings.TrimPrefix(path, prefix)
		parts := strings.Split(rel, "/")
		switch {
		case len(parts) == 1 && rel == "fiscalizacao.json":
			var shard searchFiscalShard
			if err := decodeStrictFile(dir, path, &shard); err != nil || shard.Schema != SearchFiscalSchema || shard.Release != release || shard.Count != len(shard.Records) {
				return fmt.Errorf("portalcheck: invalid fiscal search file")
			}
			for _, row := range shard.Records {
				if !fiscalRecordIDShape.MatchString(row.RecordID) || (row.StationID != "" && !isUUID(row.StationID)) || (row.UF != "" && !isUF(row.UF)) {
					return fmt.Errorf("portalcheck: invalid fiscal search row")
				}
				if _, ok := files["fiscalizacao/registro/"+row.RecordID+"/index.html"]; !ok {
					return fmt.Errorf("portalcheck: fiscal search row without record page")
				}
			}
			fiscal = true
		case len(parts) == 1:
			// UF shards are checked by checkSearchArtifacts.
		case len(parts) == 2 && parts[0] == "p":
			key := strings.TrimSuffix(parts[1], ".json")
			var shard searchPrefixShard
			if !searchPrefixKey.MatchString(key) || decodeStrictFile(dir, path, &shard) != nil ||
				shard.Schema != SearchPrefixSchema || shard.Release != release || shard.Key != key || shard.Count != len(shard.Stations) || shard.Count == 0 {
				return fmt.Errorf("portalcheck: invalid prefix search file %s", rel)
			}
			if err := checkStationRows(shard.Stations); err != nil {
				return err
			}
		case len(parts) == 2 && parts[0] == "m":
			code := strings.TrimSuffix(parts[1], ".json")
			var shard searchShard
			if decodeStrictFile(dir, path, &shard) != nil || shard.Schema != SearchSchema || shard.Release != release ||
				shard.Municipality != code || cities[code] == "" || shard.UF != cities[code] || shard.Count != len(shard.Stations) {
				return fmt.Errorf("portalcheck: invalid city search file %s", rel)
			}
			if err := checkStationRows(shard.Stations); err != nil {
				return err
			}
			seenCities++
		case len(parts) == 2 && parts[0] == "precos":
			fuel := strings.TrimSuffix(parts[1], ".json")
			var shard searchPriceShard
			if !fuels[fuel] || decodeStrictFile(dir, path, &shard) != nil || shard.Schema != SearchPricesSchema ||
				shard.Release != release || shard.Fuel != fuel || shard.Count != len(shard.Rows) {
				return fmt.Errorf("portalcheck: invalid price search file %s", rel)
			}
			for _, row := range shard.Rows {
				if row.LowWeeks != nil && (fuel != parityGasoline || shard.Unit != "L" || *row.LowWeeks < 0 || *row.LowWeeks > frequencyWeeks) {
					return fmt.Errorf("portalcheck: invalid gasoline frequency in price search")
				}
				if !isUUID(row.ID) || row.Milli <= 0 || (row.UF != "" && !isUF(row.UF)) {
					return fmt.Errorf("portalcheck: invalid price search row")
				}
			}
			seenFuels++
		default:
			return fmt.Errorf("portalcheck: unexpected search file %s", rel)
		}
	}
	if seenCities != len(cities) || seenFuels != len(fuels) || fiscal != index.Fiscal {
		return fmt.Errorf("portalcheck: search index census mismatch")
	}
	return nil
}

func validSearchAddress(address string) bool {
	return address != "" && addressComponent(address) == address && !addressMunicipalityCode.MatchString(address)
}

// checkStationRows validates strictly decoded station rows (the struct is
// the key allowlist) without re-encoding each row.
func checkStationRows(rows []searchStation) error {
	for _, row := range rows {
		if !isUUID(row.ID) || strings.TrimSpace(row.Name) == "" || strings.TrimSpace(row.SearchName) == "" {
			return fmt.Errorf("portalcheck: invalid search station row")
		}
		if row.AddressLine != "" && !validSearchAddress(row.AddressLine) {
			return fmt.Errorf("portalcheck: invalid search address line")
		}
		if row.CNPJ != "" {
			parsed, err := kernel.ParseCNPJ(row.CNPJ)
			if err != nil || parsed.Normalized() != row.CNPJ {
				return fmt.Errorf("portalcheck: invalid search CNPJ")
			}
		}
		if row.UF != "" && row.UF != "sem-uf" && !isUF(row.UF) {
			return fmt.Errorf("portalcheck: invalid search UF")
		}
	}
	return nil
}

// decodeStrictFile decodes one JSON document into target, refusing unknown
// keys (the public allowlist is the struct) and trailing data.
func decodeStrictFile(dir, path string, target any) error {
	body, err := readSearchDocument(dir, path, nil, nil)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("trailing data")
	}
	return nil
}
