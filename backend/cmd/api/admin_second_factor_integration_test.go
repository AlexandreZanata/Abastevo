//go:build integration

package main

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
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
		req.Header.Set("Idempotency-Key", "11111111-1111-4111-8111-111111111111")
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

// B-BR-BO-40..46 through the real process and the runtime database role: the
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
	confirmed := session.call(http.MethodPost, "/v1/admin/second-factor/confirm", `{"code":"`+admindomain.TOTPCode(secret, step)+`"}`, 200)
	recovery, _ := confirmed["recovery_codes"].([]any)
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
