//go:build integration

package main

import (
	"net/http"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// VAL-38: exercise the production API process with the reviewed service
// login and no worker. Liveness can never substitute for readiness.
func TestAPIKeepsRestoredTrafficClosedUntilTrackingIsRecovered(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	login := runtimeLogin{role: role, secret: secret}
	ctx := t.Context()
	if _, err := f.Admin.Exec(ctx, `REFRESH MATERIALIZED VIEW public.tracking_restore_generation WITH NO DATA`); err != nil {
		t.Fatal(err)
	}
	h, _ := startAPIProcess(t, login.dsn(t, f.AdminDSN), "ANPFUEL_ENTERPRISE_ENABLED=true")
	status := func(path string, want int) {
		t.Helper()
		response, err := h.client.Get(h.base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s returned %d, want %d", path, response.StatusCode, want)
		}
	}
	status("/health/live", http.StatusOK)
	status("/health/ready", http.StatusServiceUnavailable)
	status("/v1/orgs/"+f.Organizations[0].ID+"/reports/exports/list", http.StatusServiceUnavailable)
	if _, err := f.Admin.Exec(ctx, `REFRESH MATERIALIZED VIEW public.tracking_restore_generation`); err != nil {
		t.Fatal(err)
	}
	h.becomesReady()
	var confirmed bool
	if err := f.Admin.QueryRow(ctx, `SELECT r.generation=g.generation FROM public.tracking_restore_receipt r
 CROSS JOIN public.tracking_restore_generation g WHERE r.singleton`).Scan(&confirmed); err != nil || !confirmed {
		t.Fatal("ready without a matching generation", err)
	}
	h.accountLogin("syntheticrestore")
}
