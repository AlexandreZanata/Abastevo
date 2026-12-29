package review

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func candidate() Facts {
	return Facts{Competence: "2026-11-01", Regime: "SIMPLES_ME_EPP", ProviderCity: "5107925", ServiceCity: "5107925", ServiceCode: "010101"}
}

// B-BR-FIS-024. A possible national route still needs all three reviews.
func TestFindingsOrderAndCutoff(t *testing.T) {
	const local = "5107925"
	for _, tc := range []struct {
		name, competence, day, regime, provider, service string
		want                                             []string
	}{
		{"cutoff day", "2026-11-01", "2026-11-01", "SIMPLES_ME_EPP", local, local, []string{"NATIONAL_REVIEW"}},
		{"before cutoff", "2026-10-31", "2026-12-01", "SIMPLES_ME_EPP", local, local, []string{"HISTORICAL_ROUTE"}},
		{"leap day", "2028-02-29", "2028-03-01", "SIMPLES_ME_EPP", local, local, []string{"NATIONAL_REVIEW"}},
		{"future day", "2028-02-29", "2028-02-28", "SIMPLES_ME_EPP", local, local, []string{"FUTURE_COMPETENCE"}},
		{"different place", "2027-01-01", "2027-01-01", "SIMPLES_ME_EPP", local, "0000001", []string{"OTHER_SERVICE_CITY"}},
		{"same other city", "2027-01-01", "2027-01-01", "SIMPLES_ME_EPP", "0000001", "0000001", []string{"OUTSIDE_SORRISO"}},
		{"places and date before profile", "2027-01-02", "2027-01-01", "UNKNOWN", "0000001", local, []string{"OUTSIDE_SORRISO", "OTHER_SERVICE_CITY", "FUTURE_COMPETENCE", "REGIME_UNKNOWN"}},
		{"other regime before cutoff", "2026-10-01", "2027-01-01", "OTHER", local, local, []string{"OTHER_REGIME"}},
		{"MEI before cutoff", "2026-10-01", "2027-01-01", "MEI", local, local, []string{"MEI_REVIEW"}},
		{"future historical", "2026-10-31", "2026-10-01", "SIMPLES_ME_EPP", local, local, []string{"FUTURE_COMPETENCE", "HISTORICAL_ROUTE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := Facts{Competence: tc.competence, Regime: tc.regime, ProviderCity: tc.provider, ServiceCity: tc.service, ServiceCode: "000001"}
			want := append(tc.want, "VERIFY_CLASSIFICATION", "VERIFY_TAX_RULES", "VERIFY_CREDENTIALS")
			got, err := f.Findings(tc.day)
			if !f.Valid() || err != nil || !slices.Equal(got, want) {
				t.Fatalf("got %v, %v, want %v", got, err, want)
			}
		})
	}
}

func TestCompetenceUsesRestrictedTSData(t *testing.T) {
	for day, valid := range map[string]bool{"1999-12-31": false, "2000-02-29": true, "2099-12-31": true, "2100-01-01": false} {
		f := candidate()
		f.Competence = day
		if f.Valid() != valid {
			t.Errorf("incorrect TSData bound for %s", day)
		}
	}
	if _, err := candidate().Findings("2100-01-01"); err != nil {
		t.Fatal("server day is independent of DPS date bounds")
	}
}

func TestRejectInvalidCivilDaysAndInputs(t *testing.T) {
	invalid := func(f Facts) {
		t.Helper()
		got, err := f.Findings("2027-01-01")
		if f.Valid() || got != nil || err != ErrInvalid {
			t.Fatal("invalid facts produced findings")
		}
	}
	for _, day := range []string{"", "0000-01-01", "2026-02-29", "2100-02-29", "2026-12-00", "2026-13-01", "2026-04-31", "2026-1-02", "2026-01-2", " 2026-12-01", "2026-12-01T00:00:00Z"} {
		f := candidate()
		if got, err := f.Findings(day); got != nil || err != ErrInvalid {
			t.Fatalf("invalid review day %q produced findings", day)
		}
		f.Competence = day
		invalid(f)
	}
	for _, regime := range []string{"", "mei", "SIMPLES", "UNKNOWN ", "OTHER\n"} {
		f := candidate()
		f.Regime = regime
		invalid(f)
	}
	for _, city := range []string{"", "0000000", "000001", "12345678", "12345a7", "12345²", " 123456"} {
		f := candidate()
		f.ProviderCity = city
		invalid(f)
		f = candidate()
		f.ServiceCity = city
		invalid(f)
	}
	for _, code := range []string{"", "000000", "12345", "0123456", "123.45", "1234²", "12345\n"} {
		f := candidate()
		f.ServiceCode = code
		invalid(f)
	}
}

func TestFactsJSONAndDiagnosticRedaction(t *testing.T) {
	f := candidate()
	raw, err := json.Marshal(f)
	if err != nil || string(raw) != `{"competence":"2026-11-01","regime":"SIMPLES_ME_EPP","provider_city":"5107925","service_city":"5107925","service_code":"010101"}` {
		t.Fatal("unexpected facts contract")
	}
	if fmt.Sprintf("%+v", f) != "[private fiscal review]" || fmt.Sprintf("%#v", f) != "[private fiscal review]" {
		t.Fatal("diagnostics reveal submitted fields")
	}
}
