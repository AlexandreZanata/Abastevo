//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// B-BR-EMP-647..648: the operator sees every company waiting for the pilot,
// and only those, and opens one of them once.
func TestOperatorApprovesOneWaitingPilot(t *testing.T) {
	fx := suspensionFixture(t)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT ON org_platform_index TO "+role); err != nil {
		t.Fatal(err)
	}
	const origin = "https://company.example.invalid"
	admin := &adminhttp.Handler{Service: fx.adminService, Origin: origin, ClientIP: func(*http.Request) (string, error) { return "198.51.100.12", nil }}
	router := chi.NewRouter()
	if err := enterprisesuite.RegisterAdmin(router, enterprisesuite.Options{Enabled: true, Pool: fx.f.Runtime}, admin); err != nil {
		t.Fatal(err)
	}
	send := func(method, path, key string, body map[string]any, edit func(*http.Request)) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, origin+path, bytes.NewReader(raw))
		r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: fx.credentials.Token})
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			r.Header.Set("X-Admin-CSRF", fx.credentials.CSRFToken)
			r.Header.Set("Idempotency-Key", key)
		}
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("%s %s is cacheable", method, path)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: %d %q", method, path, w.Code, w.Body.String())
		}
		return w.Code, out
	}
	waiting := func() []map[string]any {
		t.Helper()
		code, out := send(http.MethodGet, "/v1/admin/pilots", "", nil, nil)
		if code != 200 {
			t.Fatalf("queue answered %d", code)
		}
		items := []map[string]any{}
		for _, item := range out["items"].([]any) {
			items = append(items, item.(map[string]any))
		}
		return items
	}
	if got := waiting(); len(got) != 0 {
		t.Fatalf("a demonstration company waits for approval: %v", got)
	}
	command, err := d.NewCreation(d.CreationInput{OperationID: onboardingID(t), Profile: d.Profile{Name: "Transportes Piloto", TimeZone: "America/Cuiaba", Kinds: []d.Kind{d.Other}}, UnitName: "Matriz", Terms: d.TermsAcceptance{Version: d.PilotTermsVersion, Digest: d.PilotTermsDigest, Accepted: true}})
	if err != nil {
		t.Fatal(err)
	}
	created, _, err := fx.onboarding.Create(t.Context(), fx.actor, command)
	if err != nil {
		t.Fatal(err)
	}
	got := waiting()
	if len(got) != 1 || got[0]["organization_id"] != created.OrgID.String() || got[0]["name"] != "Transportes Piloto" || got[0]["revision"] != float64(1) || got[0]["requested_at"] == "" || len(got[0]) != 4 {
		t.Fatalf("queue = %v", got)
	}
	path := "/v1/admin/organizations/" + created.OrgID.String() + "/approve"
	body := map[string]any{"schema_version": 1, "revision": 1, "reason": "Empresa conferida por telefone"}
	for name, c := range map[string]struct {
		want int
		edit func(*http.Request)
	}{
		"company session": {401, func(r *http.Request) {
			r.Header.Set("Cookie", "__Host-empresas-session="+fx.credentials.Token)
		}},
		"no csrf":        {403, func(r *http.Request) { r.Header.Del("X-Admin-CSRF") }},
		"foreign origin": {403, func(r *http.Request) { r.Header.Set("Origin", "https://foreign.example.invalid") }},
		"no key":         {400, func(r *http.Request) { r.Header.Del("Idempotency-Key") }},
	} {
		if code, _ := send(http.MethodPost, path, onboardingID(t), body, c.edit); code != c.want {
			t.Fatalf("%s answered %d, want %d", name, code, c.want)
		}
	}
	for name, c := range map[string]struct {
		path string
		body map[string]any
		want int
	}{
		"stale revision":        {path, map[string]any{"schema_version": 1, "revision": 2, "reason": "Empresa conferida por telefone"}, 409},
		"short reason":          {path, map[string]any{"schema_version": 1, "revision": 1, "reason": "ok"}, 422},
		"unknown field":         {path, map[string]any{"schema_version": 1, "revision": 1, "reason": "Empresa conferida por telefone", "roles": "x"}, 400},
		"demonstration company": {"/v1/admin/organizations/" + fx.scope.OrgID().String() + "/approve", body, 404},
		"unknown company":       {"/v1/admin/organizations/" + onboardingID(t) + "/approve", body, 404},
	} {
		if code, _ := send(http.MethodPost, c.path, onboardingID(t), c.body, nil); code != c.want {
			t.Fatalf("%s answered %d, want %d", name, code, c.want)
		}
	}
	if len(waiting()) != 1 {
		t.Fatal("a refused approval left the queue")
	}
	// Two operators decide at once: one approval, one conflict.
	keys := []string{onboardingID(t), onboardingID(t)}
	codes := make([]int, 2)
	var group sync.WaitGroup
	for i := range keys {
		group.Go(func() { codes[i], _ = send(http.MethodPost, path, keys[i], body, nil) })
	}
	group.Wait()
	winner := keys[0]
	if codes[1] == 200 {
		winner = keys[1]
	}
	if codes[0]+codes[1] != 200+409 {
		t.Fatalf("concurrent approvals answered %v", codes)
	}
	if code, out := send(http.MethodPost, path, winner, body, nil); code != 200 || out["approved"] != true || out["capability_revision"] != float64(1) {
		t.Fatalf("replay answered %d %v", code, out)
	}
	if len(waiting()) != 0 {
		t.Fatal("an approved company still waits")
	}
	var events, audits int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='capability.enabled' AND actor_id=$2::uuid),
		(SELECT count(*) FROM admin_audit_events WHERE action='admin.organization.approve' AND target_id=$1::text AND reason='Empresa conferida por telefone')`, created.OrgID.String(), fx.session.ID).Scan(&events, &audits); err != nil || events != 1 || audits != 1 {
		t.Fatalf("company events %d, platform events %d, err=%v", events, audits, err)
	}
	scope := scopeFor(t, created.OrgID.String())
	active, _, err := fx.onboarding.Repository.ActivateOrganization(t.Context(), scope, fx.actor, created.MembershipID, onboardingID(t), 1)
	if err != nil || active.State != d.Active {
		t.Fatal("the owner could not conclude an approved setup", err)
	}
	// The queue never becomes a second path into company data.
	var columns string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT string_agg(attname, ',' ORDER BY attnum) FROM pg_attribute WHERE attrelid='org_platform_index'::regclass AND attnum>0`).Scan(&columns); err != nil || columns != "org_id,state,pilot,approved,requested_at" {
		t.Fatalf("index columns %q err=%v", columns, err)
	}
	if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE org_platform_index SET approved=true`); err == nil || !strings.Contains(err.Error(), "42501") {
		t.Fatalf("the serving role can edit the index: %v", err)
	}
}
