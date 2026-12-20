//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	adminstore "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entstore "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/adapters"
	premium "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	subdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/go-chi/chi/v5"
)

// B-BR-ADM-15 and BUC-ADM-15.
func TestAdminCLIRuntimeGrantsAndAudit(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 4)
	if _, err := f.Admin.Exec(ctx, "INSERT INTO accounts (id,alias,status) VALUES ($1,'synthetic-operator-test','active')", adminTarget); err != nil {
		t.Fatal(err)
	}
	key := syntheticAdminKey()
	hash := admindomain.HashKey(key)
	h := adminhttp.Handler{
		Origin:       "https://admin.example.invalid",
		AllowedCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		CursorSecret: bytes.Repeat([]byte{'a'}, 32),
		ClientIP:     func(*http.Request) (string, error) { return "127.0.0.1", nil },
		Service: &adminapp.Service{Store: adminstore.NewStore(pool), Grants: entstore.NewStore(pool),
			Clock: time.Now, NewID: newUUID, Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}},
	}
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	server := httptest.NewServer(router)
	defer server.Close()
	run := func(ok bool, args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		err := runAdminClient(args, adminCLITestEnv(server.URL), strings.NewReader(key+"\n"), &out)
		if (err == nil) != ok || bytes.Contains(out.Bytes(), []byte(key)) || (!ok && out.Len() > 0) || (ok && !json.Valid(out.Bytes())) {
			t.Fatalf("command %s expected success=%v, err=%v", args[0], ok, err)
		}
		return out.Bytes()
	}
	if raw := run(true, "accounts", "--q", "synthetic-operator", "--access", "none"); !bytes.Contains(raw, []byte(adminTarget)) {
		t.Fatal("directory search")
	}
	// Verify the same Premium capability gate used by the app on the runtime
	// login, including immediate denial after an operator revokes the grant.
	checkPremium := func(allowed bool) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		store := premium.NewStore(pool)
		for _, capability := range subdomain.PremiumCapabilities() {
			err := store.RequireAdminCapability(ctx, tx, adminTarget, capability)
			if (allowed && err != nil) || (!allowed && !errors.Is(err, subdomain.ErrDenied)) {
				t.Fatalf("capability=%s allowed=%v err=%v", capability, allowed, err)
			}
		}
	}
	checkPremium(false)
	grant := []string{"grant", "--account", adminTarget, "--days", "010", "--reason", "synthetic operator request"}
	var result adminapp.CreateGrantResult
	if err := json.Unmarshal(run(true, grant...), &result); err != nil || result.Grant.EndAt == nil || result.Grant.EndAt.Sub(result.Grant.StartAt) != 10*24*time.Hour {
		t.Fatal("unexpected grant duration")
	}
	checkPremium(true)
	first := result.Grant.ID
	run(false, grant...)
	replace := append(grant, "--replace", first)
	if err := json.Unmarshal(run(true, replace...), &result); err != nil || result.Replaced == nil || result.Replaced.ID != first || result.Grant.ID == first {
		t.Fatal("replacement failed")
	}
	run(false, replace...)
	checkPremium(true)
	last := result.Grant.ID
	for _, args := range [][]string{{"account", "--account", adminTarget}, {"grants", "--state", "ACTIVE", "--tier", "PRO"}, {"audit", "--action", "admin.grant.create", "--target-id", last}} {
		if !bytes.Contains(run(true, args...), []byte(last)) {
			t.Fatalf("command %s did not return grant", args[0])
		}
	}
	run(true, "revoke", "--grant", last, "--reason", "synthetic operator revocation")
	run(false, "revoke", "--grant", last, "--reason", "synthetic operator revocation")
	checkPremium(false)
	var sessions, events, active int
	if err := f.Admin.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM admin_sessions WHERE revoked_at IS NULL),
		(SELECT count(*) FROM admin_audit_events WHERE action IN ('admin.grant.create','admin.grant.revoke')),
		(SELECT count(*) FROM entitlement_grants WHERE account_id=$1 AND state='ACTIVE')`, adminTarget).Scan(&sessions, &events, &active); err != nil || sessions != 0 || events != 4 || active != 0 {
		t.Fatalf("sessions=%d events=%d grants=%d err=%v", sessions, events, active, err)
	}
}
