package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

const adminTarget = "11111111-1234-4123-8123-111111111111"

func TestAdminCLICommands(t *testing.T) {
	for _, tc := range []struct{ cmd, want string }{
		{"accounts", "/accounts"},
		{"accounts --limit 5 --q alias --access none --status active --cursor page", "/accounts?access=none&cursor=page&limit=5&q=alias&status=active"},
		{"account --account " + adminTarget, "/accounts/" + adminTarget},
		{"grants --state ACTIVE --tier PRO", "/grants?state=ACTIVE&tier=PRO"},
		{"grant --account " + adminTarget + " --days 30 --reason support-reference --replace " + adminTarget, "/accounts/" + adminTarget + "/grants"},
		{"revoke --grant " + adminTarget + " --reason support-reference", "/grants/" + adminTarget + "/revoke"},
		{"audit --action admin.grant.create --target-id " + adminTarget, "/audit?action=admin.grant.create&target_id=" + adminTarget},
		{"usage --days 1", "/usage?days=1"},
		{"overview --days 400", "/owner-overview?days=400"},
		{"affiliates --after ABCDE --live=false", "/pauta/affiliates?after=ABCDE&live=false"},
	} {
		cmd, err := parseAdminCommand(strings.Fields(tc.cmd))
		if err != nil || cmd.path != "/v1/admin"+tc.want {
			t.Fatalf("%s: %s %v", tc.cmd, cmd.path, err)
		}
	}
	for _, bad := range []string{
		"accounts --key secret", "accounts --q ab", "accounts --status legacy", "accounts --limit 101", "accounts --access free",
		"account --account ../../session", "grant --account " + adminTarget + " --reason support-reference",
		"grant --account " + adminTarget + " --days 1 --reason short", "grant --days 1826 --account " + adminTarget + " --reason support-reference",
		"grant --account " + adminTarget + " --days 1 --reason support-reference --replace true",
		"grant --account " + adminTarget + " --days 1 --days 2 --reason support-reference",
		"revoke --account " + adminTarget + " --reason support-reference", "grants --tier unknown", "grants --state unknown",
		"overview --days 401", "usage --days 0", "affiliates --days 10", "audit --limit 0",
	} {
		if _, err := parseAdminCommand(strings.Fields(bad)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe command %s", bad)
		}
	}
}

func syntheticAdminKey() string {
	return admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{'k'}, 32))
}

func adminCLITestEnv(serverURL string) func(string) string {
	u, _ := url.Parse(serverURL)
	return func(name string) string {
		switch name {
		case "ANPFUEL_HTTP_ADDR":
			return u.Host
		case "ANPFUEL_ADMIN_ORIGIN":
			return "https://admin.example.invalid"
		}
		return ""
	}
}

func TestAdminCLIRequestSessionAndLogout(t *testing.T) {
	key := syntheticAdminKey()
	csrf, token := admindomain.NewToken(bytes.Repeat([]byte{'c'}, 32)), admindomain.NewToken(bytes.Repeat([]byte{'s'}, 32))
	events := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		events <- r.Method + " " + r.URL.Path
		if r.Header.Get("Origin") != "https://admin.example.invalid" || r.Header.Get("X-Forwarded-For") != "" {
			t.Error("origin or forwarding")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/admin/session" && r.Method == "POST" {
			var body struct {
				Key string `json:"key"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Key != key || r.URL.RawQuery != "" {
				t.Error("invalid login")
			}
			http.SetCookie(w, &http.Cookie{Name: "__Host-abv_admin", Value: token, Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteStrictMode})
			_ = json.NewEncoder(w).Encode(map[string]string{"csrf_token": csrf})
			return
		}
		cookie, err := r.Cookie("__Host-abv_admin")
		if err != nil || cookie.Value != token || r.Header.Get("X-Admin-CSRF") != csrf || !admindomain.ValidUUID(r.Header.Get("Idempotency-Key")) {
			t.Error("missing authorization")
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		var body struct {
			Tier      string
			Days      int
			Reason    string
			Replace   bool
			ReplaceID string `json:"replace_id"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Tier != "PRO" || body.Days != 30 || body.Reason != "support-reference" || !body.Replace || body.ReplaceID != adminTarget {
			t.Error("grant body")
		}
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"grant":{}}`))
	}))
	defer server.Close()
	var out bytes.Buffer
	err := runAdminClient([]string{"grant", "--account", adminTarget, "--days", "30", "--reason", "support-reference", "--replace", adminTarget}, adminCLITestEnv(server.URL), strings.NewReader(key+"\n"), &out)
	if err != nil || strings.TrimSpace(out.String()) != `{"grant":{}}` {
		t.Fatal("grant output or error", err)
	}
	for _, want := range []string{"POST /v1/admin/session", "POST /v1/admin/accounts/" + adminTarget + "/grants", "DELETE /v1/admin/session"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatal(got)
			}
		default:
			t.Fatal("missing operation", want)
		}
	}
}

func TestAdminCLIRefusesUntrustedOriginRedirectAndSensitiveError(t *testing.T) {
	key := syntheticAdminKey()
	for _, origin := range []string{"", "http://outside.example.invalid", "https://example.invalid/?leak", "https://user@example.invalid", "https://example.invalid#leak"} {
		getenv := func(string) string { return origin }
		if err := runAdminClient([]string{"accounts", "--via-origin"}, getenv, strings.NewReader(key), &bytes.Buffer{}); err == nil {
			t.Fatal("invalid origin accepted")
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/admin/session" {
			t.Error("followed redirect")
		}
		w.Header().Set("Location", "/leaked")
		w.WriteHeader(307)
		_, _ = w.Write([]byte(key))
	}))
	defer server.Close()
	for _, value := range []string{key, key + "\n" + key, "bad"} {
		var out bytes.Buffer
		err := runAdminClient([]string{"accounts"}, adminCLITestEnv(server.URL), strings.NewReader(value), &out)
		if err == nil || strings.Contains(err.Error(), key) || out.Len() != 0 {
			t.Fatal("credential disclosure or accepted redirect")
		}
	}
}

func TestAdminCLIAffiliateSetRequiresExplicitFields(t *testing.T) {
	base := []string{"affiliate-set", "--account", adminTarget, "--code", "local-7", "--bps", "0750", "--status", "suspended", "--revision", "0", "--reason", "synthetic review"}
	reject := func(args []string) {
		t.Helper()
		if _, err := parseAdminCommand(args); err == nil {
			t.Fatal("invalid affiliate decision accepted")
		}
	}
	for i := 1; i < len(base); i += 2 {
		reject(append(append([]string{}, base[:i]...), base[i+2:]...))
		reject(append(append([]string{}, base...), base[i:i+2]...))
	}
	for i, invalid := range map[int][]string{
		2:  {"invalid", "00000000-0000-0000-0000-000000000000"},
		4:  {"short!", "AB", "-PRE", "CODE-"},
		6:  {"0", "-1", "10001", "4294967297", "0x10", "1.0"},
		8:  {"true", "enabled", "inactive", ""},
		10: {"-1", "9223372036854775808", "1.2", "0x10"},
		12: {"short", "invalid\nreason", strings.Repeat("x", 501)},
	} {
		for _, v := range invalid {
			args := append([]string{}, base...)
			args[i] = v
			reject(args)
		}
	}
	reject(append(base, "--enabled"))
	reject(append(base, "--live=false"))
	cmd, err := parseAdminCommand(base)
	if err != nil || cmd.path != "/v1/admin/pauta/affiliates" || string(cmd.body) != `{"active":false,"bps":750,"code":"LOCAL-7","partner_id":"`+adminTarget+`","reason":"synthetic review","revision":0}` {
		t.Fatal("affiliate suspension must include false and revision zero", err)
	}
}
