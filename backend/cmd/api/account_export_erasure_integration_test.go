//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Every erasure route of the composed API discards the account export
// (B-BR-EXP-06): each of the three stores is wired to it in main.
func TestAccountExportIsDiscardedByTheComposedErasureRoutes(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_export_erasures")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	dsn := login.dsn(t, ownerDSN)
	h, _ := startAPIProcess(t, dsn, "ANPFUEL_ACCOUNT_EXPORT_ENABLED=true")
	h.becomesReady()
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ports := privacyapp.AccountExportPorts{NewID: jobs.NewUUIDv4, Store: privacyadapters.AccountExportStore{Pool: pool}, Source: privacyadapters.AccountSource{Pool: pool}}

	account, session := h.accountLogin("exporterasures")
	key := h.enroll(newAPIKey(t))
	if _, err := owner.Exec(context.Background(), "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", account, key.contributor, key.fp); err != nil {
		t.Fatal(err)
	}
	body := func(extra map[string]string) []byte {
		fields := map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]}
		for name, value := range extra {
			fields[name] = value
		}
		raw, _ := json.Marshal(fields)
		return raw
	}
	for _, route := range []struct {
		path  string
		extra map[string]string
	}{
		{"/v1/ledger/erase", nil},
		{"/v1/alerts/erase", nil},
		{"/v1/cloud/erase", map[string]string{"dataset": "all"}},
	} {
		opened := h.call(h.req("POST", "/v1/accounts/exports", body(nil)), http.StatusAccepted)
		id := opened["export"].(map[string]any)["id"].(string)
		if err := privacyapp.BuildAccountExport(context.Background(), ports, id); err != nil {
			t.Fatal(err)
		}
		h.call(h.signed(key, "POST", route.path, body(route.extra)), http.StatusOK)
		var parts int
		var expired bool
		if err := owner.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM account_export_chunks WHERE request_id = id), expires_at <= now()
			FROM account_export_requests WHERE id = $1`, id).Scan(&parts, &expired); err != nil {
			t.Fatal(err)
		}
		if parts != 0 || !expired {
			t.Errorf("%s left the export in place: %d parts, expired %v", route.path, parts, expired)
		}
	}
}
