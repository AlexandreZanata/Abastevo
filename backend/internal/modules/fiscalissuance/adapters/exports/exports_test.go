package exports

import (
	"errors"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// B-BR-FIS-254, 256 and 259. Each kind declares its rights and accepts exactly
// its parameters.
func TestFormatsDeclareRightsAndParameters(t *testing.T) {
	formats := append(Accountant(nil, nil), ArchiveMonth{})
	registry, err := app.NewRegistry(formats...)
	if err != nil {
		t.Fatal(err)
	}
	period := `{"from":"2026-01","to":"2026-12"}`
	for _, tc := range []struct{ kind, rights, parameters string }{
		{EntryListKind, "fiscal.ledger.read", period},
		{IncomeKind, "fiscal.ledger.read", period},
		{OpenBalanceKind, "fiscal.ledger.read fin.payment.record", `{}`},
		{CashListKind, "fiscal.ledger.read fin.payment.record", period},
		{ArchiveMonthKind, "fiscal.document.read fiscal.document.export", `{"day":"2026-12-22","month":"2026-12"}`},
	} {
		format, ok := registry.Lookup(tc.kind)
		if !ok {
			t.Fatal("kind not admitted", tc.kind)
		}
		rights := []string{}
		for _, p := range app.DataPermissions(format) {
			rights = append(rights, string(p))
		}
		if got := strings.Join(rights, " "); got != tc.rights {
			t.Errorf("%s needs %s", tc.kind, got)
		}
		if out, err := format.Canonical([]byte(tc.parameters)); err != nil || string(out) != tc.parameters {
			t.Errorf("%s refused its parameters: %v", tc.kind, err)
		}
		for _, bad := range []string{``, `null`, `[]`, `{"from":"2026-01"}`, `{"from":"2026-12","to":"2026-01"}`, `{"from":"2025-12","to":"2026-12"}`, `{"from":"2026-01","to":null}`,
			`{"from": "2026-01","to":"2026-12"}`, `{"from":"2026-01","org_id":"x","to":"2026-12"}`, `{"day":"","month":"2026-12"}`, `{"day":"2026-11-30","month":"2026-12"}`, `{"month":"2026-13"}`, `{"Month":"2026-12"}`} {
			if _, err := format.Canonical([]byte(bad)); !errors.Is(err, domain.ErrInvalid) {
				t.Errorf("%s accepted %s", tc.kind, bad)
			}
		}
		if format.Produce(t.Context(), app.ProduceInput{}, nil) == nil {
			t.Errorf("%s produced a file without a database", tc.kind)
		}
	}
	for _, f := range formats[:4] {
		if spec := f.(accountantList).spec; spec.Validate() != nil {
			t.Errorf("%s has an invalid description", spec.Kind)
		}
	}
}

// B-BR-FIS-146 and 257. The month of a fact is the month of its declared day,
// and the manifest that leaves the product must say so.
func TestDayColumnsNameTheDeclaredDay(t *testing.T) {
	for _, spec := range []domain.ListSpec{entrySpec, cashSpec} {
		for _, c := range spec.Columns {
			if c.Name == "reporting_day" && (!strings.Contains(c.Note, "declared") || strings.Contains(c.Note, "when the fact was recorded")) {
				t.Errorf("%s describes another day: %s", spec.Kind, c.Note)
			}
		}
	}
}

// A sum that does not fit an integer cell has no file, never a rounded one.
func TestExactRefusesWhatDoesNotFit(t *testing.T) {
	if _, err := exact("-9223372036854775808"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"9223372036854775808", "1.0", ""} {
		if _, err := exact(raw); !errors.Is(err, app.ErrUnavailable) {
			t.Errorf("%q was accepted", raw)
		}
	}
}
