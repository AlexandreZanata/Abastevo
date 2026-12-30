package adapters

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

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
					if err != nil || len(volume.rows) > volumeRows || !strings.Contains(row.detail, volume.partDigest) {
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
