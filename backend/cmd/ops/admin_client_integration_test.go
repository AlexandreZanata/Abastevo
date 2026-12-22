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
	affiliatehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters/http"
	affiliateapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/application"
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

// B-BR-ADM-16 and BUC-ADM-16. Only the isolated test router can enable
// partner changes. Both clients use the normal admin login and middleware.
func TestAdminCLIAffiliateSetRuntime(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 4)
	const other = "22222222-1234-4123-8123-222222222222"
	if _, err := f.Admin.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-cli-partner','active'), ($2,'synthetic-cli-other','active')", adminTarget, other); err != nil {
		t.Fatal(err)
	}
	key := syntheticAdminKey()
	hash := admindomain.HashKey(key)
	serve := func(enabled bool) string {
		t.Helper()
		guard := &adminhttp.Handler{
			Origin:       "https://admin.example.invalid",
			AllowedCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
			ClientIP:     func(*http.Request) (string, error) { return "127.0.0.1", nil },
			Service:      &adminapp.Service{Store: adminstore.NewStore(pool), Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}},
		}
		router := chi.NewRouter()
		guard.RegisterRoutes(router)
		router.Group(func(r chi.Router) {
			r.Use(guard.AdminMiddleware()...)
			affiliatehttp.Admin{Guard: guard, Enabled: enabled}.RegisterRoutes(r)
		})
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		return server.URL
	}
	off, on := serve(false), serve(true)
	apply := func(server, owner, bps, status, revision, wantErr string) affiliateapp.Partner {
		t.Helper()
		args := []string{"affiliate-set", "--account", owner, "--code", "test-7", "--bps", bps, "--status", status, "--revision", revision, "--reason", "synthetic partner review"}
		var out bytes.Buffer
		err := runAdminClient(args, adminCLITestEnv(server), strings.NewReader(key+"\n"), &out)
		if wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), wantErr) || out.Len() != 0 {
				t.Fatalf("expected %s, got %v", wantErr, err)
			}
			return affiliateapp.Partner{}
		}
		var partner affiliateapp.Partner
		if err != nil || json.Unmarshal(out.Bytes(), &partner) != nil || partner.Code != "TEST-7" || partner.PartnerID != owner || partner.Active != (status == "active") {
			t.Fatalf("unexpected partner response err=%v", err)
		}
		return partner
	}
	apply(off, adminTarget, "750", "active", "0", "HTTP 404")
	if got := apply(on, adminTarget, "750", "active", "0", ""); got.Revision != 1 || got.BPS != 750 {
		t.Fatal("create")
	}
	apply(on, adminTarget, "751", "active", "0", "HTTP 409")
	apply(on, other, "751", "active", "1", "HTTP 409")
	if got := apply(on, adminTarget, "1200", "active", "1", ""); got.Revision != 2 || got.BPS != 1200 {
		t.Fatal("rate update")
	}
	apply(on, adminTarget, "1000", "suspended", "1", "HTTP 409")
	if got := apply(on, adminTarget, "1200", "suspended", "2", ""); got.Revision != 3 || got.BPS != 1200 {
		t.Fatal("suspension")
	}
	apply(off, adminTarget, "1200", "active", "3", "HTTP 404")
	var partners, changes, activeSessions int
	if err := f.Admin.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM pauta_affiliates WHERE code='TEST-7' AND partner_id=$1::uuid AND NOT active AND bps=1200 AND revision=3),
		(SELECT count(*) FROM admin_audit_events WHERE action='admin.pauta.affiliate' AND target_id=$1::uuid::text AND reason='synthetic partner review'),
		(SELECT count(*) FROM admin_sessions WHERE revoked_at IS NULL)`, adminTarget).Scan(&partners, &changes, &activeSessions); err != nil || partners != 1 || changes != 3 || activeSessions != 0 {
		t.Fatalf("partners=%d events=%d sessions=%d err=%v", partners, changes, activeSessions, err)
	}
}
