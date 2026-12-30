package adapters

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// Before the legacy expense projection catches up there is no reporting
// day. Never turn a known purchase into a certified empty period.
func TestStatementNeedsAttributionOnlyForPeriods(t *testing.T) {
	doc := demoReport(FuelingStatementPDFKind, 0)
	doc.fueling(demoExport, demoExport, "DIESEL_S10", "L", 12000, 6543, doc.asOf, "EXTERNAL", "")
	history, err := (reportSeries{}).document(t.Context(), doc)
	if err != nil || len(history.rows) != 1 || !strings.Contains(history.rows[0].detail, "Dia pendente") {
		t.Fatal("lost a legacy fueling or invented a local day", err)
	}
	filter := reportSeries{start: "2026-12-01", end: "2026-12-31"}
	if _, err := filter.document(t.Context(), doc); err != exportapp.ErrUnavailable {
		t.Fatal("issued a series before a purchase was attributed", err)
	}
}

// BR-RPT-007. An isolated page must distinguish an explicit vehicle filter
// from a fleet report whose rows happen to cover just one vehicle.
func TestPeriodVolumeShowsItsVehicleFilterOnEveryPage(t *testing.T) {
	const asset = "88888888-8888-4888-b888-888888888888"
	for k, kind := range []string{TripLogbookPDFKind, FuelingStatementPDFKind} {
		t.Run(kind, func(t *testing.T) {
			r := demoReport(kind, 0)
			r.exportID = fmt.Sprintf("a66b9c00-d685-47b5-ae01-%012d", k+1)
			for i := range pageRows + 1 {
				id := fmt.Sprintf("5544689e-86fc-4639-b1a3-%012d", i)
				// The unit in Cuiabá still reports the previous day when
				// company time in São Paulo has just passed midnight.
				at := time.Date(2026, 12, 20-i, 3, 30, 0, 0, time.UTC)
				day := at.Add(-4 * time.Hour).Format(time.DateOnly)
				if kind == TripLogbookPDFKind {
					r.trip(id, asset, day, at)
				} else {
					r.fueling(id, asset, "DIESEL_S10", "L", 48000, 31152, at, "EXTERNAL", day)
				}
			}
			spec := reportSeries{start: "2026-12-01", end: "2026-12-20", asset: asset}
			index, err := spec.document(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := index.render(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			spec.indexID, spec.expected, spec.volume = r.exportID, fmt.Sprintf("%x", sha256.Sum256(raw)), 1
			r.exportID = fmt.Sprintf("3fd61388-e3a3-4ff1-9f1b-%012d", k+1)
			volume, err := spec.document(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			raw, err = volume.render(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			proof, err := domain.InspectReport(r.exportID, raw)
			if err != nil || !proof.ValidFor(r.exportID) || len(proof.Pages) != 2 {
				t.Fatal("invalid volume receipt", err)
			}
			labels := []string{volume.basis, "Filtro por veículo   /   " + asset}
			if kind == TripLogbookPDFKind {
				labels = append(labels, "Veículo (ID curto)")
			}
			for i := range proof.Pages {
				_, part, _ := bytes.Cut(raw, []byte(fmt.Sprintf("\n%%ABASTEVO-TEXT %d ", i+1)))
				page, _, _ := bytes.Cut(part, []byte("\nendstream\n"))
				for _, label := range labels {
					if bytes.Count(page, pdfLabel(label)) != 1 {
						t.Errorf("missing or repeated header %q on page %d", label, i+1)
					}
				}
			}
			if dir := os.Getenv("ABASTEVO_SYNTHETIC_REPORT_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, "filtered-"+kind), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			spec.asset = ""
			if _, err := spec.document(t.Context(), r); err != domain.ErrIntegrity {
				t.Fatal("a changed filter must invalidate the published index")
			}
			volume.vehicleFilter = strings.Repeat(asset, 6)
			if _, err := volume.render(t.Context()); err != domain.ErrTooLarge {
				t.Fatal("an overflowing vehicle filter must fail the export")
			}
		})
	}
}

func TestPeriodReportVolumesCoverEachRowAndMatchThePublishedIndex(t *testing.T) {
	for _, kind := range []string{TripLogbookPDFKind, FuelingStatementPDFKind} {
		for _, n := range []int{201, 2000} {
			t.Run(fmt.Sprintf("%s/%d", kind, n), func(t *testing.T) {
				original := demoReport(kind, n)
				spec := reportSeries{start: "2025-01-01", end: "2026-12-31"}
				index, e := spec.document(t.Context(), original)
				if e != nil || !index.index || len(index.rows) != (n+volumeRows-1)/volumeRows {
					t.Fatal("invalid index", e)
				}
				raw, e := index.render(t.Context())
				if e != nil {
					t.Fatal(e)
				}
				proof, e := domain.InspectReport(index.exportID, raw)
				if e != nil || !proof.ValidFor(index.exportID) {
					t.Fatal("invalid index proof", e)
				}
				spec.expected, spec.indexID = proof.File, index.exportID
				seen := map[string]bool{}
				serials := map[string]bool{proof.Serial: true}
				next := 0
				var cents int64
				for part, row := range index.rows {
					spec.volume = part + 1
					current := original
					current.exportID = fmt.Sprintf("3fd61388-e3a3-4ff1-9f1b-%012d", spec.volume)
					volume, err := spec.document(t.Context(), current)
					if err != nil || volume.vehicleFilter != "" || len(volume.rows) > volumeRows || !strings.Contains(row.detail, volume.partDigest) {
						t.Fatal("unexpected part", err)
					}
					sink, _ := domain.NewSink(domain.DefaultLimits())
					if e = volume.write(t.Context(), sink); e != nil {
						t.Fatal(e)
					}
					file, e := sink.Take()
					if e != nil || !bytes.Contains(file.Bytes, []byte(volume.rows[0].source)) {
						t.Fatal("missing content", e)
					}
					p, e := domain.InspectReport(current.exportID, file.Bytes)
					if e != nil || !p.ValidFor(current.exportID) || serials[p.Serial] || file.SHA256 != p.File || len(p.Pages) != (len(volume.rows)+pageRows-1)/pageRows {
						t.Fatal("invalid proof", e)
					}
					serials[p.Serial] = true
					cents += volume.paid
					for _, entry := range volume.rows {
						if seen[entry.source] || entry.source != original.rows[next].source {
							t.Fatal("duplicate or reordered record")
						}
						seen[entry.source] = true
						next++
					}
				}
				if len(seen) != n || cents != original.paid {
					t.Fatal("incomplete series")
				}
				original.rows[0].source += "changed"
				if _, err := spec.document(t.Context(), original); err != domain.ErrIntegrity {
					t.Fatal("mutated source not caught")
				}
				t.Logf("%d unique rows, %d volumes, %d distinct receipts, %d cents, index %x", len(seen), len(index.rows), len(serials), cents, sha256.Sum256(raw))
			})
		}
	}
}
