package adapters

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// B-BR-EMP-585/857: refuse incomplete periods and unsupported options instead
// of silently ignoring them. The complete package admits no filters.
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
	for _, raw := range []string{`{"period_start":"0000-01-01"}`, `{"period_end":"2026-12-01","period_start":"2026-12-02"}`, `{"basis":"CASH"}`} {
		if _, err := canonical(PeriodSummaryPDFKind, raw); !errors.Is(err, domain.ErrInvalid) {
			t.Error("a misleading summary was admitted", raw)
		}
	}
	for _, raw := range []string{`{}`, `{"period_end":"2026-12-31","period_start":"2026-12-01"}`, `{"include_pending":true}`} {
		if got, err := canonical(PeriodSummaryPDFKind, raw); err != nil || string(got) != raw {
			t.Fatal("period summary filter", raw, string(got), err)
		}
	}
}

func TestReportsRequireCompleteWindowOrExactIndexVolume(t *testing.T) {
	for _, f := range ExportFormats(nil, nil) {
		if f.Kind() != TripLogbookPDFKind && f.Kind() != FuelingStatementPDFKind {
			continue
		}
		for _, raw := range []string{`{"period_start":"2026-12-01","period_end":"2026-12-31"}`, `{"index_id":"` + demoExport + `","volume":1}`} {
			if _, e := f.Canonical([]byte(raw)); e != nil {
				t.Fatal("complete report rejected", e)
			}
		}
		for _, raw := range []string{`{"volume":1}`, `{"period_start":"2026-12-01","period_end":"2026-11-30"}`, `{"index_id":"` + demoExport + `","volume":0}`, `{"index_id":"` + demoExport + `","volume":1,"asset_id":"` + demoExport + `"}`, `{"period_start":"2026-12-01","period_end":"2026-12-01","asset_id":"invalid"}`} {
			if _, e := f.Canonical([]byte(raw)); e == nil {
				t.Fatal("invalid filter")
			}
		}
	}
}
