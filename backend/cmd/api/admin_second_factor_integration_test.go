//go:build integration

package main

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	defensedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

const secondFactorOrigin = "https://admin.test.invalid"

type adminProbe struct {
	h            apiHarness
	cookie, csrf string
}

func (p *adminProbe) call(method, path, body string, want int) map[string]any {
	p.h.t.Helper()
	var raw []byte
	if body != "" {
		raw = []byte(body)
	}
	req := p.h.req(method, path, raw)
	req.Header.Set("Origin", secondFactorOrigin)
	if p.cookie != "" {
		req.Header.Set("Cookie", "__Host-abv_admin="+p.cookie)
		req.Header.Set("X-Admin-CSRF", p.csrf)
		req.Header.Set("Idempotency-Key", operationID(p.h.t))
	}
	res, err := p.h.client.Do(req)
	if err != nil {
		p.h.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		p.h.t.Fatalf("%s %s: %d, want %d: %.200s", method, path, res.StatusCode, want, data)
	}
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	for _, cookie := range res.Cookies() {
		if cookie.Name == "__Host-abv_admin" && cookie.Value != "" {
			p.cookie = cookie.Value
			p.csrf, _ = out["csrf_token"].(string)
		}
	}
	return out
}

// B-BR-BO-60..66 through the real process and the runtime database role: the
// key turns the feature on, and taking it away gives the old login back even to
// a person who enrolled.
func TestAdminSecondFactorInTheRunningAPI(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_second_factor")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	adminKey := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	env := []string{"ANPFUEL_ADMIN_KEY_SHA256=" + admindomain.HashKey(adminKey), "ANPFUEL_ADMIN_ORIGIN=" + secondFactorOrigin}
	on, _ := startAPIProcess(t, login.dsn(t, ownerDSN), append(env, "ANPFUEL_ADMIN_TOTP_KEY="+base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))))...)
	keyOnly := `{"key":"` + adminKey + `"}`
	withCode := func(code string) string { return `{"key":"` + adminKey + `","code":"` + code + `"}` }

	session := &adminProbe{h: on}
	session.call(http.MethodPost, "/v1/admin/session", keyOnly, 200)
	if got := session.call(http.MethodGet, "/v1/admin/second-factor", "", 200); got["state"] != "NONE" {
		t.Fatalf("state %v", got)
	}
	session.call(http.MethodPost, "/v1/admin/second-factor", `{"key":"wrong"}`, 403)
	enrolment := session.call(http.MethodPost, "/v1/admin/second-factor", keyOnly, 201)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrolment["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	// The next step is already accepted and stays ahead of the confirmation.
	step := admindomain.TOTPStep(time.Now())
	session.call(http.MethodPost, "/v1/admin/second-factor/confirm", `{"code":"`+admindomain.TOTPCode(secret, step)+`"}`, 204)
	recovery, _ := enrolment["recovery_codes"].([]any)
	if len(recovery) != admindomain.RecoveryCodeCount {
		t.Fatalf("recovery codes %d", len(recovery))
	}

	fresh := &adminProbe{h: on}
	fresh.call(http.MethodPost, "/v1/admin/session", keyOnly, 403)
	fresh.call(http.MethodPost, "/v1/admin/session", withCode(admindomain.TOTPCode(secret, step)), 403)
	fresh.call(http.MethodPost, "/v1/admin/session", withCode(admindomain.TOTPCode(secret, step+1)), 200)
	recovered := &adminProbe{h: on}
	recovered.call(http.MethodPost, "/v1/admin/session", withCode(recovery[0].(string)), 200)

	off, _ := startAPIProcess(t, login.dsn(t, ownerDSN), env...)
	plain := &adminProbe{h: off}
	plain.call(http.MethodPost, "/v1/admin/session", withCode("123456"), 400)
	plain.call(http.MethodPost, "/v1/admin/session", keyOnly, 200)
	plain.call(http.MethodGet, "/v1/admin/second-factor", "", 404)

	recovered.call(http.MethodPost, "/v1/admin/second-factor/disable", `{"code":"`+recovery[1].(string)+`"}`, 204)
	(&adminProbe{h: on}).call(http.MethodPost, "/v1/admin/session", keyOnly, 200)

	var secrets int
	if err := owner.QueryRow(t.Context(), `SELECT count(*) FROM admin_audit_events WHERE reason LIKE '%'||$1||'%'`, enrolment["secret"]).Scan(&secrets); err != nil || secrets != 0 {
		t.Fatalf("audit secrets %d %v", secrets, err)
	}
}

// B-BR-BO-65 with the active defence: the panel sends the key, is asked for the
// code and sends both. That is one good login, not a refused entry.
func TestTheSecondStepOfALoginIsNoRefusedEntry(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_second_factor_defense")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	adminKey := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	api, _ := startAPIProcess(t, login.dsn(t, ownerDSN), "ANPFUEL_ADMIN_KEY_SHA256="+admindomain.HashKey(adminKey), "ANPFUEL_ADMIN_ORIGIN="+secondFactorOrigin,
		"ANPFUEL_ADMIN_TOTP_KEY="+base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
		"ANPFUEL_DEFENSE_MODE=suggest", "ANPFUEL_DEFENSE_POLICY="+defensetest.Policy, "TMPDIR="+t.TempDir())
	keyOnly := `{"key":"` + adminKey + `"}`

	panel := &adminProbe{h: api}
	panel.call(http.MethodPost, "/v1/admin/session", keyOnly, 200)
	overview := func() (got adapters.Overview) {
		raw, err := json.Marshal(panel.call(http.MethodGet, "/v1/admin/defense", "", 200))
		if err == nil {
			err = json.Unmarshal(raw, &got)
		}
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	until := func(what string, ok func(adapters.Overview) bool) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); !ok(overview()); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, overview().Open)
			}
		}
	}
	choose := func(mode string, revision int) {
		t.Helper()
		panel.call(http.MethodPost, "/v1/admin/defense/settings", fmt.Sprintf(`{"mode":%q,"revision":%d,"reason":"synthetic replay of the defence"}`, mode, revision), 200)
		until(mode, func(o adapters.Overview) bool { return len(o.Servers) == 1 && o.Servers[0].Mode == mode })
	}
	choose("observe", 1)

	enrolment := panel.call(http.MethodPost, "/v1/admin/second-factor", keyOnly, 201)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrolment["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	panel.call(http.MethodPost, "/v1/admin/second-factor/confirm", `{"code":"`+admindomain.TOTPCode(secret, admindomain.TOTPStep(time.Now()))+`"}`, 204)
	for _, code := range enrolment["recovery_codes"].([]any)[:6] {
		person := &adminProbe{h: api}
		person.call(http.MethodPost, "/v1/admin/session", keyOnly, 403)
		person.call(http.MethodPost, "/v1/admin/session", `{"key":"`+adminKey+`","code":"`+code.(string)+`"}`, 200)
	}
	// The report with the next mode also stores what the logins opened.
	choose("suggest", 2)
	if i := openIncident(overview(), defensedomain.AdminAttempt); i != nil {
		t.Fatalf("six good logins are an incident with %d refused entries", i.Count)
	}
	for range 4 {
		(&adminProbe{h: api}).call(http.MethodPost, "/v1/admin/session", `{"key":"`+adminKey+`","code":"000000"}`, 403)
	}
	until("the refused codes", func(o adapters.Overview) bool { return openIncident(o, defensedomain.AdminAttempt) != nil })
}
