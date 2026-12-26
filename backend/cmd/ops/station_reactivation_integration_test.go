//go:build integration

package main

import (
	"bytes"
	"strings"
	"testing"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// The operator and the worker work on the login that the release script makes:
// it reads the registry, puts the station back, writes the audit trail and reads
// the decision again at the next run.
func TestReactivateOnTheRuntimeScriptRole(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 2)
	stations := directory.NewRepository(pool)
	canon, store := directory.RegistryCanonicalizer{Repo: stations}, registry.NewPGStore(pool)
	refresh := func(edition string) {
		t.Helper()
		csv := "CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO\n" + reactivatedCNPJ + ";POSTO SINTETICO LTDA;3550308;SP;CANCELADA\n"
		if report, err := registry.StageCSV(ctx, store, edition, strings.NewReader(csv), registry.Limits{MaxBytes: 1 << 20, MaxRows: 10, BatchSize: 10}); err != nil || report.State != "complete" {
			t.Fatalf("stage %s: %+v, %v", edition, report, err)
		}
		if _, err := registry.ReconcileRun(ctx, store, canon, registry.SourceCSV, edition); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		t.Helper()
		var out string
		if err := f.Admin.QueryRow(ctx, `SELECT concat_ws(' ', (SELECT status FROM directory_stations), count(*), min(reason), min(after->>'status'))
			FROM admin_audit_events WHERE action = 'admin.station.reactivate' AND target_type = 'station'`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	refresh("day-1")
	request, err := parseStationReactivation([]string{"--cnpj", reactivatedCNPJ, "--reason", "mistake of the registry", "--operator", "op-7"}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := reactivateStation(ctx, &out, stations, request); err != nil || !strings.Contains(out.String(), "--against-registry revoked --apply") || state() != "revoked 0" {
		t.Fatalf("the first answer: %v, %s\n%s", err, state(), out.String())
	}
	if strings.Contains(out.String(), reactivatedCNPJ) {
		t.Error("the answer shows the CNPJ")
	}
	request.Against, request.Apply = "revoked", true
	const done = "active 1 operator op-7: mistake of the registry active"
	if err := reactivateStation(ctx, &out, stations, request); err != nil || state() != done {
		t.Fatalf("applied: %v, %s", err, state())
	}
	if err := reactivateStation(ctx, &out, stations, request); err == nil || state() != done {
		t.Errorf("repeated: %v, %s", err, state())
	}
	if _, err := registry.ReconcileRun(ctx, store, canon, registry.SourceCSV, "day-1"); err != nil || state() != done {
		t.Errorf("a retry of the edition that the operator read: %v, %s", err, state())
	}
	refresh("day-2")
	if got := state(); got != "revoked"+strings.TrimPrefix(done, "active") {
		t.Errorf("the next edition: %s", got)
	}
}
