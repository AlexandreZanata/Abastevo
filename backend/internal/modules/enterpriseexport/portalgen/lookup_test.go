package portalgen

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestLookupUsesPublishedEdition(t *testing.T) {
	snapshot := writeFixture(t)
	writeOfficialFixture(t, snapshot)
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, SiteURL: "https://abastevo.com.br", LandingURL: "https://abastevo.com.br", Indexable: true}); err != nil {
		t.Fatal(err)
	}
	for file, need := range map[string][]string{
		"consultar/index.html":    {"data-portal-finder", "data-address-controls", `id="fuel-state"`, `id="resumo"`, `id="estados"`, "consult-scene-"},
		"fiscalizacao/index.html": {"data-fiscal-directory", "data-portal-fiscal", `id="status-filter"`, `id="detalhes-publicacao"`, `<details class="publication-ids">`, "Janeiro de 2026", "CURRENT_COMPANY_ONLY", "check-scene-"},
	} {
		body := readPortal(t, out, file)
		for _, part := range need {
			if !strings.Contains(body, part) {
				t.Errorf("%s missing %s", file, part)
			}
		}
	}
	files, err := filepath.Glob(filepath.Join(out, "dados/busca/*/fiscalizacao.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one release file %v, %v", files, err)
	}
	var data struct{ Records []map[string]string }
	if err = json.Unmarshal([]byte(readPortal(t, "", files[0])), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Records) != 3 {
		t.Fatal("unexpected number of records")
	}
	found := false
	for _, r := range data.Records {
		if r["p"] == "48000.1/2025-11" && r["due"] == "28/02/2025" {
			found = true
		}
		if r["i"] == "" && (r["n"] != "" || r["ln"] != "" || r["u"] != "") {
			t.Fatal("unconfirmed company associated with a station")
		}
	}
	if !found {
		t.Error("proceeding and payment date missing from the same release")
	}
}

func TestLookupSourcePrecision(t *testing.T) {
	for _, tt := range []struct{ raw, precision, want string }{
		{"2026-01", "MONTH", "Janeiro de 2026"},
		{"2026-10-25", "DAY", "25 de outubro de 2026"},
		{"2026-02-30", "DAY", "2026-02-30 (DAY)"},
		{"2026-06", "", "2026-06"},
		{"2026", "YEAR", "2026 (YEAR)"},
		{"", "MONTH", "Não informada"},
	} {
		if got := sourceDate(tt.raw, tt.precision); got != tt.want {
			t.Errorf("%s rendered as %q", tt.raw, got)
		}
	}
}
