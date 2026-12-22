//go:build integration

package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStationNamesActualRustV3AdmissionAndPreparedRollback(t *testing.T) {
	preparer := os.Getenv("ANPFUEL_TEST_PREPARER_PATH")
	if preparer == "" {
		t.Fatal("ANPFUEL_TEST_PREPARER_PATH required for actual Rust v3")
	}
	dir := t.TempDir()
	write := func(name string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("registry.csv", []byte("CODIGOISIMP;AUTORIZACAO;DATAPUBLICACAO;RAZAOSOCIAL;CNPJ;ENDERECO;COMPLEMENTO;BAIRRO;CEP;UF;MUNICIPIO;BANDEIRA;DATAVINCULACAO\nSNA-TEST;SYNTHETIC;01/01/2024; [P25-TEST] Legal LTDA ;91000000000066;TEST STREET 100;UNIT A;TEST DISTRICT;01000000;SP;TEST CITY;BRANCA;01/01/2023\n"))
	write("aliases.json", []byte(`{"entries":[{"uf":"SP","ibge":"3550308","aliases":["TEST CITY"]}]}`))
	names := []byte("{\"schema_version\":\"rfb-station-names-v1\",\"cnpj\":\"91000000000066\",\"trade_name\":\"[P25-TEST] Trade\",\"active\":true,\"observed_at\":\"2026-10-01\"}\n")
	write("rfb.jsonl", names)
	sum := sha256.Sum256(names)
	descriptor := map[string]any{"format_version": "registry-name-inputs-v1", "inputs": []any{map[string]any{"source": "rfb", "profile": "rfb-station-names-v1", "file": "rfb.jsonl", "reference": "https://example.invalid/rfb", "edition": "synthetic", "sha256": hex.EncodeToString(sum[:]), "bytes": len(names), "rows": 1}}}
	raw, _ := json.Marshal(descriptor)
	write("names.json", raw)
	cmd := exec.Command(preparer, filepath.Join(dir, "registry.csv"), filepath.Join(dir, "aliases.json"), filepath.Join(dir, "out"), "https://example.invalid/registry", "synthetic", "55555555-1111-4111-8111-111111111111", "2026-11-03T00:00:00Z", "--name-inputs", filepath.Join(dir, "names.json"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic prep: %s: %v", out, err)
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "out", name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	manifest := read("manifest.json")
	streams := BatchStreams{Assertions: read(PrepAssertionsFile), Candidates: read(PrepCandidatesFile), Quarantine: read(PrepQuarantineFile)}
	if _, err := ValidateBatch(manifest, streams); err != nil {
		t.Fatal(err)
	}
	var row BatchAssertion
	if err := decodeStrict([]byte(strings.TrimSpace(string(streams.Assertions))), &row, "synthetic"); err != nil {
		t.Fatal(err)
	}
	a, err := mapAssertionRow(row)
	if err != nil || a.LegalName != " [P25-TEST] Legal LTDA " || a.TradeName != "[P25-TEST] Trade" || a.DisplayName != a.TradeName || a.Address["street"] != "TEST STREET" || a.Address["municipio"] != "TEST CITY" {
		t.Fatalf("v3 mapping %+v: %v", a, err)
	}
	pool, store := preparedPool(t)
	var decoded BatchManifest
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded.NameInputs[0].SHA256 = vectorChecksum("tamper")
	bad, _ := json.Marshal(decoded)
	var before, after int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM registry_source_runs").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBatch(context.Background(), store, bad, streams); err == nil {
		t.Fatal("in-memory loader admitted unbound names")
	}
	if _, err := LoadPreparedBatch(context.Background(), pool, bad, preparedOpener(streams)); err == nil {
		t.Fatal("prepared loader admitted unbound names")
	}
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM registry_source_runs").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("invalid names left a partial run")
	}
	for range 2 {
		reports, err := LoadPreparedBatch(context.Background(), pool, manifest, preparedOpener(streams))
		if err != nil {
			t.Fatal(err)
		}
		if reports["registry-13col"].Accepted != 1 {
			t.Fatal(reports)
		}
		assertions, err := store.ListAssertions(context.Background(), reports["registry-13col"].RunID)
		if err != nil || len(assertions) != 1 || assertions[0].DisplayName != "[P25-TEST] Trade" || assertions[0].LegalName != a.LegalName || assertions[0].TradeNameProvenance == nil || assertions[0].TradeNameProvenance.SHA256 != hex.EncodeToString(sum[:]) || assertions[0].AddressSource != "anp" || assertions[0].SourceDisplayName != "[P25-TEST] Legal LTDA" {
			t.Fatalf("v3 staging %+v: %v", assertions, err)
		}
	}
}

// A new names file, as every change of the official list makes, adds the rows
// of the stations that changed and no copy of the others. The other rows keep
// the provenance of the file that first said it.
func TestStationNamesNewFileStoresOnlyChangedStations(t *testing.T) {
	preparer := os.Getenv("ANPFUEL_TEST_PREPARER_PATH")
	if preparer == "" {
		t.Fatal("ANPFUEL_TEST_PREPARER_PATH required for actual Rust v3")
	}
	ctx := context.Background()
	pool, store := preparedPool(t)
	load := func(run string, cnpjs ...string) []Assertion {
		t.Helper()
		dir := t.TempDir()
		csv := "CODIGOISIMP;AUTORIZACAO;DATAPUBLICACAO;RAZAOSOCIAL;CNPJ;ENDERECO;COMPLEMENTO;BAIRRO;CEP;UF;MUNICIPIO;BANDEIRA;DATAVINCULACAO\n"
		names := ""
		for _, cnpj := range cnpjs {
			csv += "SNA-TEST;SYNTHETIC;01/01/2024;[P25-TEST] Legal LTDA;" + cnpj + ";TEST STREET 100;;TEST DISTRICT;01000000;SP;TEST CITY;BRANCA;01/01/2023\n"
			names += `{"schema_version":"rfb-station-names-v1","cnpj":"` + cnpj + `","trade_name":"[P25-TEST] Trade","active":true,"observed_at":"2026-10-01"}` + "\n"
		}
		sum := sha256.Sum256([]byte(names))
		descriptor, _ := json.Marshal(map[string]any{"format_version": "registry-name-inputs-v1", "inputs": []any{map[string]any{"source": "rfb", "profile": "rfb-station-names-v1", "file": "rfb.jsonl", "reference": "https://example.invalid/rfb", "edition": "synthetic " + run, "sha256": hex.EncodeToString(sum[:]), "bytes": len(names), "rows": len(cnpjs)}}})
		for name, raw := range map[string]string{"registry.csv": csv, "rfb.jsonl": names, "names.json": string(descriptor), "aliases.json": `{"entries":[{"uf":"SP","ibge":"3550308","aliases":["TEST CITY"]}]}`} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(preparer, filepath.Join(dir, "registry.csv"), filepath.Join(dir, "aliases.json"), filepath.Join(dir, "out"), "https://example.invalid/registry", "synthetic "+run, run, "2026-11-03T00:00:00Z", "--name-inputs", filepath.Join(dir, "names.json"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("synthetic prep: %s: %v", out, err)
		}
		read := func(name string) []byte {
			t.Helper()
			raw, err := os.ReadFile(filepath.Join(dir, "out", name))
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		reports, err := LoadPreparedBatch(ctx, pool, read("manifest.json"), preparedOpener(BatchStreams{Assertions: read(PrepAssertionsFile), Candidates: read(PrepCandidatesFile), Quarantine: read(PrepQuarantineFile)}))
		if err != nil || reports["registry-13col"].Accepted != int64(len(cnpjs)) {
			t.Fatalf("%+v: %v", reports, err)
		}
		rows, err := store.ListAssertions(ctx, reports["registry-13col"].RunID)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	stored := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM registry_assertions").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := load("55555555-1111-4111-8111-111111111111", "91000000000066")
	second := load("55555555-1111-4111-8111-222222222222", "91000000000066", "91000000000147")
	if n := stored(); n != 2 || len(first) != 1 {
		t.Fatalf("%d rows stored for two stations", n)
	}
	for _, a := range second {
		want := "synthetic 55555555-1111-4111-8111-222222222222"
		if a.SourceKey == first[0].SourceKey {
			want = "synthetic 55555555-1111-4111-8111-111111111111"
			if a.Checksum != first[0].Checksum {
				t.Error("the unchanged station has a new checksum")
			}
		}
		if a.TradeName != "[P25-TEST] Trade" || a.TradeNameProvenance == nil || a.TradeNameProvenance.Edition != want {
			t.Errorf("%s: %q from %+v, want %s", a.SourceKey, a.TradeName, a.TradeNameProvenance, want)
		}
	}
}
