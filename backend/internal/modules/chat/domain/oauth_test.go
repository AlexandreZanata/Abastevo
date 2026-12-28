package domain

import (
	"net/url"
	"testing"
)

func TestOnlyBoundAuthorizationRequestsWithS256(t *testing.T) {
	client := Client{ID: "synthetic", Name: "Test chat", Redirect: "https://client.invalid/callback"}
	raw := "client_id=synthetic&redirect_uri=https://client.invalid/callback&state=once&response_type=code&code_challenge_method=S256&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM&resource=https://test.invalid/mcp&scope=prices.read+budget.prepare"
	parse := func(s string) bool {
		_, err := ParseRequest(s, []Client{client}, "https://test.invalid/mcp")
		return err == nil
	}
	if !parse(raw) {
		t.Fatal("valid request denied")
	}
	if parse(raw+"&state=again") || parse(raw+"&organization=another") {
		t.Fatal("parameter confusion")
	}
	for k, v := range map[string]string{"client_id": "other", "redirect_uri": client.Redirect + "/", "state": "", "response_type": "token", "code_challenge_method": "plain", "code_challenge": "bad", "resource": "https://different.invalid/mcp", "scope": "org.read"} {
		values, _ := url.ParseQuery(raw)
		values.Set(k, v)
		if parse(values.Encode()) {
			t.Fatal(k)
		}
	}
}

func TestRegistryRefusesAmbiguousConsentAndInsecureEndpoints(t *testing.T) {
	const origin = "https://chat.invalid"
	registered := Client{ID: "demo", Name: "Test Chat", Redirect: "https://example.invalid/callback"}
	local := Client{ID: "local", Name: "Local Chat", Redirect: "http://127.0.0.1:4848/callback"}
	if !ValidClients(origin, []Client{registered, local}) {
		t.Fatal("a fixed loopback client and an HTTPS client should be valid")
	}
	for _, invalid := range []string{"", "http://chat.invalid", origin + "/", origin + "?query", "https://user@chat.invalid"} {
		if ValidClients(invalid, []Client{registered}) {
			t.Fatal("invalid issuer", invalid)
		}
	}
	for _, bad := range []Client{
		{ID: registered.ID, Name: local.Name, Redirect: local.Redirect},
		{ID: local.ID, Name: local.Name, Redirect: registered.Redirect},
		{ID: local.ID, Name: "test chat", Redirect: local.Redirect},
		{ID: local.ID, Name: "Test  Chat ", Redirect: local.Redirect},
		{ID: local.ID, Name: " Test Chat", Redirect: local.Redirect},
		{ID: local.ID, Name: local.Name, Redirect: "http://localhost/callback"},
		{ID: local.ID, Name: local.Name, Redirect: "http://example.invalid:8080/callback"},
		{ID: local.ID, Name: local.Name, Redirect: local.Redirect + "?extra"},
		{ID: local.ID, Name: local.Name, Redirect: local.Redirect + "#extra"},
		{ID: local.ID, Name: local.Name, Redirect: "https://user@example.invalid/callback"},
	} {
		if ValidClients(origin, []Client{registered, bad}) {
			t.Errorf("ambiguous or unsafe client accepted: %v", bad)
		}
	}
}

func TestHostedCallbacksHaveCanonicalFixedAddresses(t *testing.T) {
	const issuer = "https://chat.invalid"
	for _, target := range []string{
		"https://chatgpt.com/connector_platform_oauth_redirect",
		"https://claude.ai/api/mcp/auth_callback",
		"https://oauth-redirect.googleusercontent.com/r/synthetic-123",
	} {
		client := Client{ID: "test", Name: "Synthetic", Redirect: target}
		if !ValidClients(issuer, []Client{client}) {
			t.Fatal("canonical hosted callback refused")
		}
	}
	for _, target := range []string{
		"https://*.invalid/cb", "https://client.invalid/r/*", "https://client.invalid/a//cb",
		"https://client.invalid/a/../cb", "https://client.invalid:0/cb", "https://client.invalid:99999/cb",
		"https://client.invalid/a/%2E/cb", "https://client.invalid/a%2fcb", issuer + "/cb", issuer + ":443/cb",
	} {
		if ValidClients(issuer, []Client{{ID: "test", Name: "Synthetic", Redirect: target}}) {
			t.Errorf("noncanonical callback accepted: %s", target)
		}
	}
}
