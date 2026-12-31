//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
)

// B-BR-MODULE-08: every declared anonymous probe answers with its expected
// status against the real API process running under the runtime role.
func TestEveryDeclaredModuleProbeAnswersLiveAPI(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_module_probes")
	if _, err := owner.Exec(t.Context(), expectedReadsSeed); err != nil {
		t.Fatal(err)
	}
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	h, _ := startAPIProcess(t, login.dsn(t, ownerDSN),
		"ANPFUEL_ENTERPRISE_ENABLED=true",
		"ANPFUEL_FORUM_ENABLED=true",
		"ANPFUEL_ACCOUNT_EXPORT_ENABLED=true",
		"ANPFUEL_PRICE_RANKING_ENABLED=true",
		"ANPFUEL_QUALITY_READS_ENABLED=true",
		"ANPFUEL_CHARGING_READS_ENABLED=true",
		"ANPFUEL_ROAD_COSTS_ENABLED=true",
	)
	noRedirect := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	checked := 0
	for _, contract := range modulehealth.Contracts() {
		for _, p := range contract.Probes {
			checked++
			want := p.Status
			if want == 0 {
				want = http.StatusOK
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.base+p.Path, nil)
			if err != nil {
				t.Fatalf("%s probe %q: %v", contract.Module, p.Path, err)
			}
			req.Header.Set("User-Agent", "abastevo-module-probe/1")
			resp, err := noRedirect.Do(req)
			if err != nil {
				t.Fatalf("%s probe %s failed: %v", contract.Module, p.Path, err)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if resp.StatusCode != want {
				t.Errorf("probe %s %s: status=%d want=%d body=%.200s", contract.Module, p.Path, resp.StatusCode, want, body)
			}
		}
	}
	if checked < 18 {
		t.Fatalf("only %d probes checked", checked)
	}
	t.Logf("verified %d/%d declared probes against live API", checked, checked)
}

// B-BR-MODULE-01..10: full pipeline from module_samples written by the live
// API flow -> Looker.Look opening module_incidents -> authenticated owner
// reading GET /v1/admin/module-health -> read-only monitoring role seeing
// Open() and Blind() -> 3 clean looks closing the incident.
func TestModuleHealthEndToEndAPIToBackofficeAndMonitoring(t *testing.T) {
	const (
		ownerKey = "synthetic-owner-key-for-module-health-e2e"
		origin   = "https://admin.test.invalid"
	)
	ctx := context.Background()
	ownerDSN, owner := migratedDatabase(t, "api_module_e2e")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	digest := sha256.Sum256([]byte(ownerKey))
	h, _ := startAPIProcess(t, login.dsn(t, ownerDSN),
		"ANPFUEL_FORUM_ENABLED=true",
		"ANPFUEL_ADMIN_KEY_SHA256="+hex.EncodeToString(digest[:]),
		"ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32",
		"ANPFUEL_ADMIN_ORIGIN="+origin,
	)

	// Provision dedicated read-only monitoring login from infra/db/monitoring-role.sql.
	script, err := os.ReadFile("../../../infra/db/monitoring-role.sql")
	if err != nil {
		t.Fatal(err)
	}
	monRole := "mon_e2e_" + strings.ToLower(rand.Text()[:12])
	monSecret := rand.Text()
	monIdent := pgx.Identifier{monRole}.Sanitize()
	if _, err := owner.Exec(ctx, "CREATE ROLE "+monIdent+" LOGIN NOINHERIT PASSWORD '"+monSecret+"'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = owner.Exec(context.Background(), "DROP OWNED BY "+monIdent+"; DROP ROLE IF EXISTS "+monIdent)
	})
	provision := strings.NewReplacer(`:'monitoring_role'`, "'"+monRole+"'", `:"monitoring_role"`, monIdent).Replace(string(script))
	if _, err := owner.Exec(ctx, provision); err != nil {
		t.Fatalf("provision monitoring role: %v", err)
	}
	monURL, err := url.Parse(ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	monURL.User = url.UserPassword(monRole, monSecret)
	monPool, err := pgxpool.New(ctx, monURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer monPool.Close()

	workerPool, err := pgxpool.New(ctx, login.dsn(t, ownerDSN))
	if err != nil {
		t.Fatal(err)
	}
	defer workerPool.Close()

	// Authenticate owner in the live API backoffice.
	loginBody, _ := json.Marshal(map[string]string{"key": ownerKey})
	req := h.req(http.MethodPost, "/v1/admin/session", loginBody)
	req.Header.Set("Origin", origin)
	req.Header.Set("Idempotency-Key", operationID(t))
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login status=%d body=%s", resp.StatusCode, raw)
	}
	var sessionCookie string
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-abv_admin" {
			sessionCookie = c.Value
		}
	}
	if sessionCookie == "" {
		t.Fatal("missing admin session cookie")
	}

	readOverview := func() modulehealth.Overview {
		t.Helper()
		r := h.req(http.MethodGet, "/v1/admin/module-health", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Cookie", "__Host-abv_admin="+sessionCookie)
		res, err := h.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET /v1/admin/module-health status=%d body=%s", res.StatusCode, b)
		}
		var view modulehealth.Overview
		if err := json.Unmarshal(b, &view); err != nil {
			t.Fatalf("decode overview: %v body=%s", err, b)
		}
		return view
	}

	// Simulate API flushing failing forum samples into module_samples.
	now := time.Now().UTC().Truncate(5 * time.Minute)
	if _, err := workerPool.Exec(ctx, `INSERT INTO module_samples (bucket, module, answered, failed, refused, slow)
		VALUES ($1, 'forum', 10, 10, 0, 0)`, now); err != nil {
		t.Fatal(err)
	}
	looker := modulehealth.Looker{
		Pool:      workerPool,
		Contracts: []modulehealth.Contract{{Module: "forum", Label: "Fórum", Paths: []string{"/v1/forum"}}},
		Revision:  "e2e-rev",
		Now:       func() time.Time { return now },
	}
	if err := looker.Look(ctx); err != nil {
		t.Fatalf("open look: %v", err)
	}

	// Backoffice sees BROKEN forum incident.
	view := readOverview()
	if len(view.Incidents) != 1 || view.Incidents[0].Module != "forum" || view.Incidents[0].Level != modulehealth.Broken || view.Incidents[0].ClosedAt != nil {
		t.Fatalf("overview after failure = %+v", view.Incidents)
	}
	// Monitoring read-only role sees the open incident and zero blind checks.
	open, lastLook, err := modulehealth.Open(ctx, monPool)
	if err != nil || len(open) != 1 || open[0].Module != "forum" || open[0].Level != modulehealth.Broken || lastLook.IsZero() {
		t.Fatalf("monitoring Open = %+v last=%v err=%v", open, lastLook, err)
	}
	blind, err := modulehealth.Blind(ctx, monPool)
	if err != nil || len(blind) != 0 {
		t.Fatalf("monitoring Blind = %+v err=%v, want empty", blind, err)
	}

	// Send healthy samples for 6 intervals (moving past the rolling window) until closed.
	for i := 1; i <= 6; i++ {
		now = now.Add(modulehealth.Interval)
		if _, err := workerPool.Exec(ctx, `INSERT INTO module_samples (bucket, module, answered, failed, refused, slow)
			VALUES ($1, 'forum', 10, 0, 0, 0)`, now); err != nil {
			t.Fatal(err)
		}
		if err := looker.Look(ctx); err != nil {
			t.Fatal(err)
		}
	}
	view = readOverview()
	if len(view.Incidents) != 1 || view.Incidents[0].ClosedAt == nil {
		t.Fatalf("overview after recovery = %+v, want closed incident", view.Incidents)
	}
	open, _, err = modulehealth.Open(ctx, monPool)
	if err != nil || len(open) != 0 {
		t.Fatalf("monitoring Open after recovery = %+v err=%v, want empty", open, err)
	}
}
