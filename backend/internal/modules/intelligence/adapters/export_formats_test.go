package adapters

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// B-BR-EMP-585/857: the logbook, the statement and the complete package take no
// filter, so a filter is refused instead of being ignored.
func TestReportsWithoutFiltersRefuseThem(t *testing.T) {
	canonical := func(kind, raw string) ([]byte, error) {
		for _, format := range ExportFormats(nil, nil) {
			if format.Kind() == kind {
				return format.Canonical([]byte(raw))
			}
		}
		t.Fatal("kind is not admitted", kind)
		return nil, nil
	}
	filters := []string{`{"period_start":"2026-12-01"}`, `{"period_end":"2026-12-31"}`, `{"basis":"CASH"}`, `{"include_pending":true}`, `{"include_pending":false}`}
	for _, kind := range []string{TripLogbookPDFKind, FuelingStatementPDFKind, FullOrganizationZIPKind} {
		for _, raw := range filters {
			if _, err := canonical(kind, raw); !errors.Is(err, domain.ErrInvalid) {
				t.Fatal("filter accepted without effect", kind, raw, err)
			}
		}
		if got, err := canonical(kind, ` { } `); err != nil || string(got) != `{}` {
			t.Fatal("request without filters", kind, string(got), err)
		}
	}
	for _, raw := range []string{`{}`, `{"period_end":"2026-12-31","period_start":"2026-12-01"}`, `{"include_pending":true}`} {
		if got, err := canonical(PeriodSummaryPDFKind, raw); err != nil || string(got) != raw {
			t.Fatal("period summary filter", raw, string(got), err)
		}
	}
}

var (
	pdfPageContent = regexp.MustCompile(`(?s)stream\n(.*?)endstream`)
	pdfTextLine    = regexp.MustCompile(`(?m)^\((.*)\) Tj$`)
	pdfUnescape    = strings.NewReplacer(`\\`, `\`, `\(`, `(`, `\)`, `)`)
)

// pdfPages returns the text lines of each page.
func pdfPages(raw []byte) [][]string {
	var pages [][]string
	for _, content := range pdfPageContent.FindAllSubmatch(raw, -1) {
		var lines []string
		for _, line := range pdfTextLine.FindAllSubmatch(content[1], -1) {
			lines = append(lines, pdfUnescape.Replace(string(line[1])))
		}
		pages = append(pages, lines)
	}
	return pages
}

// BR-RPT-007/015: every line reaches a page, inside its margins, and the notice
// of the report is on every page.
func TestReportPagesHoldEveryLineInsideTheMargins(t *testing.T) {
	const notice = "Synthetic notice (on every page)."
	// Letter page, 40 pt margins, 14 pt leading. Courier advances 0.6 em: 6 pt at 10 pt.
	const columns, rows = (612 - 2*40) / 6, (760 - 40) / 14
	lines := []string{"SYNTHETIC REPORT", `Org: Posto (Sao Jose) \ filial`, strings.Repeat("x", 3*columns)}
	for i := range 200 {
		lines = append(lines, fmt.Sprintf("trip=%036d asset=%036d day=2026-12-25 state=COMPLETED at=2026-12-25T12:00:00Z", i, i))
	}
	raw := buildDeterministicPDF(notice, lines)
	pages := pdfPages(raw)
	if len(pages) < 2 || bytes.Count(raw, []byte("/Type /Page ")) != len(pages) || !bytes.Contains(raw, []byte(fmt.Sprintf("/Count %d ", len(pages)))) {
		t.Fatal("page tree", len(pages))
	}
	var text strings.Builder
	for i, page := range pages {
		last := len(page) - 1
		if want := fmt.Sprintf("%s Page %d of %d", notice, i+1, len(pages)); last < 1 || page[last] != want {
			t.Fatal("page without its notice", i+1, page)
		}
		if last > rows {
			t.Fatal("lines below the bottom margin", i+1, last)
		}
		for _, line := range page {
			if len(line) > columns {
				t.Fatal("line past the right margin", i+1, line)
			}
		}
		text.WriteString(strings.Join(page[:last], ""))
	}
	if text.String() != strings.Join(lines, "") {
		t.Fatal("a line was lost, repeated or changed")
	}
	if !bytes.Equal(raw, buildDeterministicPDF(notice, lines)) {
		t.Fatal("the same report has two contents")
	}
	if single := pdfPages(buildDeterministicPDF("", lines[:1])); len(single) != 1 || len(single[0]) != 2 || single[0][1] != "Page 1 of 1" {
		t.Fatal("short report", single)
	}
}
