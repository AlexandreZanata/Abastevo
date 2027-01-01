package adapters

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

const demoExport = "1a212731-18af-41fc-8b85-bcc0f7605001"

func demoReport(kind string, count int) reportPDF {
	asOf := time.Date(2026, 12, 20, 17, 25, 0, 0, time.UTC)
	r := newReport(kind, "Transportes São Mateus • Demonstração", "America/Sao_Paulo", demoExport, "d67ab831-6288-4409-a2b9-bd14f688b86c", asOf)
	r.series = count > reportRows
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("5544689e-86fc-4639-b1a3-%012d", i)
		asset := fmt.Sprintf("6f42c1f%d-1201-4ec4-bf20-%012d", i%4, i%4)
		at := asOf.Add(-time.Duration(i) * 6 * time.Hour)
		switch kind {
		case TripLogbookPDFKind:
			r.trip(id, asset, at.Format("2006-01-02"), at)
		case FuelingStatementPDFKind:
			r.fueling(id, asset, []string{"DIESEL_S10", "GASOLINE_REGULAR", "ETHANOL"}[i%3], "L", int64(48000+i*1400), int64(31152+i*735), at, []string{"INTERNAL_TANK", "EXTERNAL"}[i%2], at.In(r.location).Format(time.DateOnly))
		}
	}
	if kind == PeriodSummaryPDFKind {
		r.summary(map[string]expenseTotal{"ALL": {amount: 2835400, approvedCount: 52, pending: 197240, pendingCount: 4}, "FUEL": {amount: 1489200, approvedCount: 34}, "MAINTENANCE": {amount: 1100200, approvedCount: 10, pending: 197240, pendingCount: 4}, "TOLL": {amount: 246000, approvedCount: 8}}, 12, 3, map[string]any{"period_start": "2026-12-01", "period_end": "2026-12-20", "include_pending": true})
	}
	return r
}

func TestReportProofMatchesEveryTextStreamAndEveryReferencePixel(t *testing.T) {
	dir := os.Getenv("ABASTEVO_SYNTHETIC_REPORT_DIR")
	vectors := map[string]any{}
	for k, kind := range []string{PeriodSummaryPDFKind, TripLogbookPDFKind, FuelingStatementPDFKind} {
		t.Run(kind, func(t *testing.T) {
			r := demoReport(kind, 14)
			r.exportID = fmt.Sprintf("1a212731-18af-41fc-8b85-bcc0f7605%03d", k+1)
			raw, err := r.render(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			proof, err := domain.InspectReport(r.exportID, raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(proof.Pages) != 1 && kind == PeriodSummaryPDFKind || len(proof.Pages) < 2 && kind != PeriodSummaryPDFKind {
				t.Fatal("unexpected pagination")
			}
			if !bytes.HasPrefix(raw, []byte("%PDF-1.4\n%ABASTEVO-REPORT 1 "+proof.Serial+" ")) || len(proof.Serial) != 32 {
				t.Fatal("missing serial")
			}
			for i, page := range proof.Pages {
				for layer, digest := range map[string]string{"TEXT": page.Text, "IMAGE": page.Image} {
					_, tail, ok := bytes.Cut(raw, []byte(fmt.Sprintf("\n%%ABASTEVO-%s %d ", layer, i+1)))
					if !ok {
						t.Fatal("missing layer")
					}
					var n int
					if _, err := fmt.Sscanf(string(tail[:12]), "%d", &n); err != nil {
						t.Fatal(err)
					}
					_, tail, ok = bytes.Cut(tail, []byte("\nstream\n"))
					if !ok || n <= 0 || len(tail) < n || !bytes.HasPrefix(tail[n:], []byte("\nendstream\n")) {
						t.Fatal("bad framing")
					}
					content := tail[:n]
					if layer == "IMAGE" {
						z, err := zlib.NewReader(bytes.NewReader(content))
						if err != nil {
							t.Fatal(err)
						}
						content, err = io.ReadAll(z)
						if err != nil || z.Close() != nil || len(content) != 1190*1684*3 {
							t.Fatal("invalid reference image")
						}
					} else if !bytes.Contains(content, []byte(proof.Serial)) || kind == TripLogbookPDFKind && !bytes.Contains(content, []byte("not a time or journey record")) {
						t.Fatal("unlabelled page")
					}
					if fmt.Sprintf("%x", sha256.Sum256(content)) != digest {
						t.Fatal("wrong digest", i, layer)
					}
				}
			}
			if _, err = domain.InspectReport("1a212731-18af-41fc-8b85-bcc0f7605777", raw); err == nil {
				t.Fatal("accepted another job")
			}
			if _, err = domain.InspectReport(r.exportID, raw[:len(raw)/2]); err == nil {
				t.Fatal("accepted truncation")
			}
			if dir != "" {
				if err = os.WriteFile(filepath.Join(dir, kind), raw, 0600); err != nil {
					t.Fatal(err)
				}
				pages := make([]any, len(proof.Pages))
				for i, p := range proof.Pages {
					pages[i] = map[string]any{"status": "VERIFIED", "serial": proof.Serial, "page": i + 1, "pages": len(proof.Pages), "issued_at": r.asOf.Add(6 * time.Second).UTC().Format(time.RFC3339), "text_sha256": p.Text, "image_sha256": p.Image}
				}
				vectors[kind] = map[string]any{"sha256": proof.File, "bytes": len(raw), "pages": pages}
			}
		})
	}
	if dir != "" && !t.Failed() && len(vectors) == 3 {
		data, err := json.MarshalIndent(vectors, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "pdf-vectors.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// pdfLabel checks the selectable string corresponding to the painted label.
func pdfLabel(s string) []byte {
	var b strings.Builder
	b.WriteString("/ActualText <FEFF")
	for _, c := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", c)
	}
	b.WriteByte('>')
	return []byte(b.String())
}

func TestReportPagesHoldEveryLineInsideTheMargins(t *testing.T) {
	for _, count := range []int{0, 1, pageRows, pageRows + 1} {
		r := demoReport(TripLogbookPDFKind, count)
		raw, err := r.render(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		n := max(1, (count+pageRows-1)/pageRows)
		if bytes.Count(raw, []byte("/Type /Page ")) != n || bytes.Count(raw, pdfLabel("Registro operacional. Não serve como controle de ponto ou jornada.")) != n {
			t.Fatal("missing page labels")
		}
		if count == 0 && !bytes.Contains(raw, pdfLabel(r.empty)) {
			t.Fatal("empty state omitted")
		}
		for i := range n {
			_, part, ok := bytes.Cut(raw, []byte(fmt.Sprintf("\n%%ABASTEVO-TEXT %d ", i+1)))
			page, _, end := bytes.Cut(part, []byte("\nendstream\n"))
			if !ok || !end || !bytes.Contains(page, pdfLabel(fmt.Sprintf("Página %02d de %02d", i+1, n))) {
				t.Fatal("numbering", i)
			}
			for _, row := range r.rows[i*pageRows : min((i+1)*pageRows, count)] {
				if bytes.Count(page, pdfLabel(row.detail)) != 1 {
					t.Fatal("missing or repeated detail", i)
				}
				for _, label := range row.columns {
					if !bytes.Contains(page, pdfLabel(label)) {
						t.Fatal("missing cell", i)
					}
				}
			}
		}
	}
	tooWide := demoReport(TripLogbookPDFKind, 1)
	tooWide.rows[0].detail = strings.Repeat("Wide text (Matriz) ", 35)
	if _, err := tooWide.render(t.Context()); err != domain.ErrTooLarge {
		t.Fatal("a row overflowed the margin", err)
	}
}

// BR-RPT-007/015. Every row and its identifying fields must fit the page once,
// even for a report spanning many pages. No silent substitution or truncation.
func TestReportPagesPreserveMaximumRowsAndNotices(t *testing.T) {
	r := demoReport(TripLogbookPDFKind, 200)
	r.orgName = strings.Repeat("São José (Matriz) \\ ", 10) + "\n%ABASTEVO-IMAGE 1 9"
	raw, err := r.render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	proof, err := domain.InspectReport(demoExport, raw)
	if err != nil || len(proof.Pages) < 2 || len(proof.Pages) > 32 || bytes.Count(raw, []byte("/Type /Page ")) != len(proof.Pages) || !bytes.Contains(raw, []byte(fmt.Sprintf("/Count %d ", len(proof.Pages)))) {
		t.Fatal("page tree", err)
	}
	for i := range 200 {
		marker := []byte(fmt.Sprintf("trip=5544689e-86fc-4639-b1a3-%012d", i))
		if bytes.Count(raw, marker) != 1 {
			t.Fatal("a row was lost, repeated or changed", i)
		}
	}
	if bytes.Count(raw, []byte("not a time or journey record")) != len(proof.Pages) {
		t.Fatal("missing notice")
	}
	if bytes.Count(raw, []byte("\n%ABASTEVO-IMAGE ")) != len(proof.Pages) {
		t.Fatal("marker injection")
	}
	again, err := r.render(t.Context())
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("non-deterministic report")
	}
}

// A company name never stops its own reports: a name that two lines cannot hold
// ends in an ellipsis.
func TestReportCutsAnOverlongCompanyName(t *testing.T) {
	for name, cut := range map[string]bool{
		strings.Repeat("🚚", 30): true, strings.Repeat("🚚", 120): true, strings.Repeat("運", 40): true,
		strings.Repeat("🚚", 5): false, strings.Repeat("TRANSPORTES W ", 8): false, strings.Repeat("Ã", 120): false,
	} {
		r := demoReport(TripLogbookPDFKind, 1)
		r.orgName = name
		raw, err := r.render(t.Context())
		if err != nil {
			t.Errorf("%q: %v", name[:8], err)
			continue
		}
		if got := bytes.Contains(raw, []byte("2026> >> BDC")); got != cut {
			t.Errorf("%q: cut %v, want %v", name[:8], got, cut)
		}
	}
}

// The query reads one record more than the page prints, so the document says
// when it is not the whole list and never presents a partial sum as a total.
func TestReportSaysWhenOlderRecordsAreLeftOut(t *testing.T) {
	bounded := regexp.MustCompile(`LIMIT \$\d+::int\s*$`)
	if (reportSeries{}).limit() != reportRows+1 || !bounded.MatchString(intelligence.ReportTrips) || !bounded.MatchString(intelligence.ReportFuelings) {
		t.Error("the queries cannot tell a full list from a cut one")
	}
	for kind, want := range map[string]struct{ notice, card, value string }{
		FuelingStatementPDFKind: {"Há registros anteriores fora deste extrato", "Total dos registros exibidos", "R$ 200,00"},
		TripLogbookPDFKind:      {"Há viagens anteriores fora deste diário", "Viagens exibidas", "200"},
	} {
		for _, count := range []int{reportRows, reportRows + 1} {
			r := demoReport(kind, 0)
			for range count {
				if kind == TripLogbookPDFKind {
					r.trip(demoExport, demoExport, "2026-12-20", r.asOf)
				} else {
					r.fueling(demoExport, demoExport, "DIESEL_S10", "L", 1000, 100, r.asOf, "EXTERNAL", "2026-12-20")
				}
			}
			p := r.prepare()
			if len(p.rows) != reportRows || p.cards[0] != (reportMetric{want.card, want.value}) || strings.Contains(p.basis, want.notice) != (count > reportRows) {
				t.Errorf("%s with %d records: %d rows, %v, %s", kind, count, len(p.rows), p.cards[0], p.basis)
			}
			r.rows = r.rows[:1]
			raw, err := r.render(t.Context())
			if err != nil || !bytes.Contains(raw, pdfLabel(want.card)) || !bytes.Contains(raw, pdfLabel(p.basis)) {
				t.Error("the notice is not on the page", kind, err)
			}
		}
	}
}

// All commercial products and operating cost categories have a human label.
// The exact code and milli-units remain in the audited source fields.
func TestReportLabelsCoverFuelAndCostVocabulary(t *testing.T) {
	r := demoReport(FuelingStatementPDFKind, 0)
	// A recorded fueling uses the fueling catalogue, a tank the products of
	// productUnit.
	units := map[string]string{}
	for _, product := range fueling.Products() {
		units[string(product.Code())] = string(product.Unit())
	}
	for _, product := range []string{"GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM_GRADE", "ETHANOL", "DIESEL_S10", "DIESEL_S500", "CNG", "ELECTRIC_AC", "ELECTRIC_DC"} {
		unit, ok := productUnit(product)
		if !ok {
			t.Fatal("unadmitted fixture", product)
		}
		units[product] = unit
	}
	// The names of the company panel (business-web/src/format.ts).
	for product, name := range map[string]string{"GASOLINE_PREMIUM_GRADE": "Gasolina Podium", "ELECTRICITY": "Energia elétrica", "ARLA_32": "ARLA 32",
		"ELECTRIC_AC": "Energia elétrica (AC)", "ELECTRIC_DC": "Energia elétrica (DC)"} {
		if units[product] == "" || reportProducts[product] != name {
			t.Errorf("%s is %q, want %q", product, reportProducts[product], name)
		}
	}
	for product, unit := range units {
		r.fueling(demoExport, demoExport, product, unit, 1234, 12501, r.asOf, "EXTERNAL", r.asOf.Format(time.DateOnly))
		row := r.rows[len(r.rows)-1]
		if row.columns[1] == product || !strings.HasPrefix(row.columns[2], "1,234 ") || row.columns[3] != "R$ 125,01" || !strings.Contains(row.source, "prod="+product) {
			t.Error("incomplete fueling label", product)
		}
	}
	if _, err := r.render(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"FUEL", "MAINTENANCE", "FINE", "LEASE", "INSURANCE", "TOLL", "PARKING", "OTHER"} {
		if reportCategory[category] == "" {
			t.Error("missing category", category)
		}
	}
}

func BenchmarkReportDelivery(b *testing.B) {
	for _, n := range []int{1, 200} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r := demoReport(TripLogbookPDFKind, n)
			b.ReportAllocs()
			for b.Loop() {
				sink, _ := domain.NewSink(domain.DefaultLimits())
				if err := r.write(b.Context(), sink); err != nil {
					b.Fatal(err)
				}
				file, err := sink.Take()
				if err != nil {
					b.Fatal(err)
				}
				p, err := domain.InspectReport(r.exportID, file.Bytes)
				if err != nil || p.File != file.SHA256 {
					b.Fatal("invalid publication")
				}
				b.ReportMetric(float64(len(file.Bytes)), "bytes/pdf")
				b.Logf("sha256 %s pages %d", p.File, len(p.Pages))
			}
		})
	}
}

func TestReportDeliveryTransfersFinalBufferAndPreservesProof(t *testing.T) {
	for _, size := range []int{1, 200} {
		r := demoReport(TripLogbookPDFKind, size)
		original, e := r.render(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		sink, _ := domain.NewSink(domain.DefaultLimits())
		if e = r.write(t.Context(), sink); e != nil {
			t.Fatal(e)
		}
		file, e := sink.Take()
		if e != nil || !bytes.Equal(original, file.Bytes) || sink.Bytes() != 0 || file.Rows != int64(size) {
			t.Fatal("delivery differs")
		}
		if _, e = sink.Write([]byte("later")); e == nil {
			t.Fatal("delivery buffer reused")
		}
		p, e := domain.InspectReport(r.exportID, file.Bytes)
		if e != nil || p.File != file.SHA256 || len(p.Pages) != (size+pageRows-1)/pageRows {
			t.Fatal("inspection differs")
		}
		limits := domain.DefaultLimits()
		limits.Bytes = int64(len(original) - 1)
		small, _ := domain.NewSink(limits)
		if e = r.write(t.Context(), small); e != domain.ErrTooLarge {
			t.Fatal("byte ceiling ignored", e)
		}
		if _, e = small.Take(); e != domain.ErrTooLarge {
			t.Fatal("partial file")
		}
	}
}

// BR-RPT-007: each document states inside itself who asked, when, in which time
// zone, for which period, on what review basis and how many records it has.
func TestReportStatesItsBasis(t *testing.T) {
	series, err := parseSeries(map[string]any{"period_start": "2026-12-01", "period_end": "2026-12-20"})
	if err != nil {
		t.Fatal(err)
	}
	for kind, basis := range map[string][]string{
		TripLogbookPDFKind:      {"Até 200 viagens recentes concluídas e aprovadas"},
		FuelingStatementPDFKind: {"Até 200 abastecimentos recentes aprovados"},
		PeriodSummaryPDFKind:    {"01/12/2026 a 20/12/2026   /   Competência   /   kpi-v1   /   Pendentes R$ 1.972,40"},
	} {
		r := demoReport(kind, 3)
		r.orgName = "Transportes Sao Mateus"
		states(t, kind, r, append(basis, "Registros exibidos 3"))
	}
	summary := newReport(PeriodSummaryPDFKind, "Transportes Sao Mateus", "America/Sao_Paulo", demoExport, "d67ab831-6288-4409-a2b9-bd14f688b86c", time.Date(2026, 12, 20, 17, 25, 0, 0, time.UTC))
	summary.summary(map[string]expenseTotal{"ALL": {}}, 0, 0, map[string]any{})
	states(t, "approved only", summary, []string{"Todo o histórico   /   Competência   /   kpi-v1   /   Somente aprovados", "Registros exibidos 0"})
	logbook := demoReport(TripLogbookPDFKind, 3)
	logbook.orgName = "Transportes Sao Mateus"
	period, err := series.document(t.Context(), logbook)
	if err != nil {
		t.Fatal(err)
	}
	states(t, "index", period, []string{"01/12/2026 a 20/12/2026   /   Somente aprovados", "Registros exibidos 1", "Registros", "3"})
	raw, err := period.render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	series.indexID, series.expected, series.volume = logbook.exportID, fmt.Sprintf("%x", sha256.Sum256(raw)), 1
	logbook.exportID = "3fd61388-e3a3-4ff1-9f1b-000000000001"
	volume, err := series.document(t.Context(), logbook)
	if err != nil {
		t.Fatal(err)
	}
	states(t, "volume", volume, []string{"Volume 1 de 1   /   01/12/2026 a 20/12/2026   /   Somente aprovados   /   Índice " + domain.ReportSerial(series.indexID), "Registros exibidos 3"})

	// An index that a company already holds did not state its review basis, and
	// its volumes can still be asked for.
	period.basis = "01/12/2026 a 20/12/2026"
	if raw, err = period.render(t.Context()); err != nil {
		t.Fatal(err)
	}
	series.expected = fmt.Sprintf("%x", sha256.Sum256(raw))
	if _, err := series.document(t.Context(), logbook); err != nil {
		t.Fatal("an index from before the change lost its volumes", err)
	}
}

func states(t *testing.T, name string, r reportPDF, lines []string) {
	t.Helper()
	raw, err := r.render(t.Context())
	if err != nil {
		t.Fatal(name, err)
	}
	head := "Referência 20/12/2026 às 14:25:00   /   America/Sao_Paulo   /   "
	for _, line := range append([]string{r.orgName, "Emissão " + r.exportID + "     /     Vínculo solicitante d67ab831-6288-4409-a2b9-bd14f688b86c"}, lines...) {
		if strings.HasPrefix(line, "Registros exibidos") {
			line = head + line
		}
		if !bytes.Contains(raw, pdfLabel(line)) {
			t.Errorf("%s does not state %q", name, line)
		}
	}
}
