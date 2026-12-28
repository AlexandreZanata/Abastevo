package domain

import (
	"net/url"
	"testing"
)

func TestOnlyBoundAuthorizationRequestsWithS256(t *testing.T) {
	client := Client{"synthetic", "Test chat", "https://client.invalid/callback"}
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
	registered := Client{"demo", "Test Chat", "https://example.invalid/callback"}
	local := Client{"local", "Local Chat", "http://127.0.0.1:4848/callback"}
	if !ValidClients(origin, []Client{registered, local}) {
		t.Fatal("a fixed loopback client and an HTTPS client should be valid")
	}
	for _, invalid := range []string{"", "http://chat.invalid", origin + "/", origin + "?query", "https://user@chat.invalid"} {
		if ValidClients(invalid, []Client{registered}) {
			t.Fatal("invalid issuer", invalid)
		}
	}
	for _, bad := range []Client{
		{registered.ID, local.Name, local.Redirect},
		{local.ID, local.Name, registered.Redirect},
		{local.ID, "test chat", local.Redirect},
		{local.ID, "Test  Chat ", local.Redirect},
		{local.ID, " Test Chat", local.Redirect},
		{local.ID, local.Name, "http://localhost/callback"},
		{local.ID, local.Name, "http://example.invalid:8080/callback"},
		{local.ID, local.Name, local.Redirect + "?extra"},
		{local.ID, local.Name, local.Redirect + "#extra"},
		{local.ID, local.Name, "https://user@example.invalid/callback"},
	} {
		if ValidClients(origin, []Client{registered, bad}) {
			t.Errorf("ambiguous or unsafe client accepted: %v", bad)
		}
	}
}
