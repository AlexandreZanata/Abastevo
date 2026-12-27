package source

import (
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Entry kinds. Listing pages are change-probed; downloads carry a filename
// shape so a compromised listing cannot redirect the fetcher to an
// unexpected object on the same host.
const (
	KindListing       = "listing"
	KindStationDetail = "station-detail"
	KindWeeklySummary = "weekly-summary"
	KindHistoricalCSV = "historical-csv"
	// KindListedWorkbook is a workbook under the survey folder with a name that
	// nobody predicted. Only the listing page leads to it (B-BR-SOURCE-02).
	KindListedWorkbook = "listed-workbook"
)

// Entry is one approved origin. Host matches exactly (subdomains never
// inherit approval); PathPrefix is a cleaned absolute prefix; FileGlob, when
// set, restricts the final path segment for downloads; Ports, when set,
// allows those explicit ports (empty means implicit 443 only, so loopback
// test servers declare theirs without weakening production entries).
type Entry struct {
	ID         string
	Host       string
	PathPrefix string
	Kind       string
	FileGlob   string
	Ports      []int
}

// Where the ANP weekly survey (LPC) lives on gov.br. The values are pinned by
// the shared contract contracts/testdata/anp-source/source-v1.json, which the
// Android app and scripts/anp-source-canary.py test against too. ANP briefly
// moved the survey from .../precos/ to .../arquivos-precos/ on 2026-12-05..06,
// then reverted it back to .../precos/ by 2026-12-07 (arquivos-precos/ now
// answers 404).
const (
	ANPHost       = "www.gov.br"
	ANPPriceRoot  = "/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/"
	ANPListingURL = "https://" + ANPHost + ANPPriceRoot + "levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas"
	ANPFilesBase  = "https://" + ANPHost + ANPPriceRoot + "arquivos-lpc/"
	// ANPSecondRoot is where the survey was in those two days of December.
	ANPSecondRoot = "/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/arquivos-precos/"
)

// Root is one place where ANP publishes the survey: the page, the folder of the
// files and the entries that open both.
type Root struct {
	ListingURL string
	FilesBase  string
	Allow      []Entry
}

// SecondRoot is the other known place of the survey. DefaultAllowlist does not
// open it: discovery goes there only while the first page does not exist
// (B-BR-SOURCE-13).
func SecondRoot() Root {
	moved := func(address string) string { return strings.Replace(address, ANPPriceRoot, ANPSecondRoot, 1) }
	root := Root{ListingURL: moved(ANPListingURL), FilesBase: moved(ANPFilesBase)}
	for _, entry := range DefaultAllowlist() {
		if strings.HasPrefix(entry.PathPrefix, ANPPriceRoot) {
			entry.ID, entry.PathPrefix = entry.ID+"-second", moved(entry.PathPrefix)
			root.Allow = append(root.Allow, entry)
		}
	}
	return root
}

// DefaultAllowlist mirrors docs/architecture/data-sources.md: the ANP price pages and
// download patterns on www.gov.br. Nothing else is fetchable until an
// explicit entry exists.
func DefaultAllowlist() []Entry {
	lpc := ANPPriceRoot
	return []Entry{
		{ID: "anp-weekly-page", Host: ANPHost, PathPrefix: lpc, Kind: KindListing},
		{ID: "anp-lpc-detail", Host: ANPHost, PathPrefix: lpc + "arquivos-lpc/",
			Kind: KindStationDetail, FileGlob: "revendas_lpc_*.xlsx"},
		{ID: "anp-lpc-summary", Host: ANPHost, PathPrefix: lpc + "arquivos-lpc/",
			Kind: KindWeeklySummary, FileGlob: "resumo_semanal_lpc_*.xlsx"},
		// Older weeks carry other names (B-BR-HIST-01): revendas_lpc-4.xlsx,
		// Revendas_LPC_2024.12.22_2024.12.28.xlsx, revendas-lpc-14-20082022.xlsx.
		{ID: "anp-lpc-history", Host: ANPHost, PathPrefix: lpc + "arquivos-lpc/",
			Kind: KindStationDetail, FileGlob: `[Rr]evendas[_\-][Ll][Pp][Cc]*.xlsx`},
		{ID: "anp-history-page", Host: "www.gov.br",
			PathPrefix: "/anp/pt-br/centrais-de-conteudo/dados-abertos/",
			Kind:       KindHistoricalCSV},
		// Last, so the known names keep their kind.
		{ID: "anp-lpc-listed", Host: ANPHost, PathPrefix: lpc + "arquivos-lpc/",
			Kind: KindListedWorkbook, FileGlob: "*.[xX][lL][sS][xX]"},
	}
}

// SurveyAllowlist is what the import of a week opens: the files of both roots.
// Only discovery and the operator give it an address.
func SurveyAllowlist() []Entry { return append(DefaultAllowlist(), SecondRoot().Allow...) }

var (
	ErrURLRejected  = errors.New("source: URL not allowlisted")
	ErrScheme       = errors.New("source: only plain https allowed")
	ErrHostMismatch = errors.New("source: host not allowlisted")
)

// Match validates a URL against the allowlist and returns its entry.
// Query strings, fragments, credentials and explicit ports are refused:
// documented ANP patterns carry none, and each is a smuggling surface.
func Match(allow []Entry, rawURL string) (Entry, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Entry{}, ErrURLRejected
	}
	if u.Scheme != "https" {
		return Entry{}, ErrScheme
	}
	if u.User != nil {
		return Entry{}, ErrURLRejected
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return Entry{}, ErrURLRejected
	}
	// An encoded dot or slash would hide a folder from the comparison below.
	escaped := strings.ToLower(u.EscapedPath())
	for _, hidden := range []string{"%2e", "%2f", "%5c"} {
		if strings.Contains(escaped, hidden) {
			return Entry{}, ErrURLRejected
		}
	}
	cleaned := path.Clean("/" + strings.TrimPrefix(u.EscapedPath(), "/"))
	// File-shaped URLs (final segment carries an extension) only match
	// entries with a filename glob, so an unexpected object on an approved
	// host can never ride on a page entry.
	looksFile := strings.Contains(path.Base(cleaned), ".")
	for _, e := range allow {
		if !strings.EqualFold(u.Hostname(), e.Host) {
			continue
		}
		if port := u.Port(); port != "" {
			listed := false
			for _, ep := range e.Ports {
				if strconv.Itoa(ep) == port {
					listed = true
					break
				}
			}
			if !listed {
				continue
			}
		}
		if !strings.HasPrefix(cleaned+"/", e.PathPrefix) {
			continue
		}
		if looksFile && e.FileGlob == "" {
			continue
		}
		if e.FileGlob != "" {
			base := path.Base(cleaned)
			ok, gerr := path.Match(e.FileGlob, base)
			if gerr != nil || !ok {
				continue
			}
		}
		return e, nil
	}
	return Entry{}, ErrHostMismatch
}
