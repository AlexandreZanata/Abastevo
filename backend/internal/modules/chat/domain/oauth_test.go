package domain

import (
	"net/url"
	"strings"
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

func TestAuthorizationIgnoresOnlyOneOptionalUILocalesHint(t *testing.T) {
	client := Client{ID: "synthetic", Name: "Test chat", Redirect: "https://client.invalid/callback"}
	const resource = "https://test.invalid/mcp"
	parse := func(raw string) (Request, error) {
		return ParseRequest(raw, []Client{client}, resource)
	}
	v := url.Values{
		"client_id": {client.ID}, "redirect_uri": {client.Redirect}, "state": {"once"},
		"response_type": {"code"}, "code_challenge_method": {"S256"},
		"code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"resource":       {resource}, "scope": {Read + " " + Prepare},
	}
	raw := v.Encode()
	want, err := parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, hint := range []string{"en-US", "pt-BR", "zh-Hant-TW en pt-BR", "es-419"} {
		got, err := parse(raw + "&ui_locales=" + url.QueryEscape(hint))
		if err != nil || got != want {
			t.Errorf("UI preference changed the request for %q", hint)
		}
	}
	for _, hint := range []string{"", "en_US", "en--US", "pt/BR", "en  pt", "en\n", "en&scope=extra", "en " + strings.Repeat("pt ", 85) + "es"} {
		if _, err := parse(raw + "&ui_locales=" + url.QueryEscape(hint)); err == nil {
			t.Error("invalid UI preference accepted")
		}
	}
	for _, suffix := range []string{"&ui_locales=en-US", "&%75i_locales=pt", "&state=other", "&unexpected=1", "&scope=other"} {
		if _, err := parse(raw + "&ui_locales=en" + suffix); err == nil {
			t.Error("extra parameter accepted")
		}
	}
	for k := range v {
		incomplete, _ := url.ParseQuery(raw)
		incomplete.Del(k)
		if _, err := parse(incomplete.Encode() + "&ui_locales=en-US"); err == nil {
			t.Errorf("hint replaced %s", k)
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

func TestIndividualRegistrationRequiresClientAuthentication(t *testing.T) {
	const origin = "https://chat.invalid"
	client := Client{ID: "personal", Name: "Individual", Redirect: "https://client.invalid/personal", Unlisted: true}
	for _, method := range []string{"", Public, SecretPost, SecretBasic} {
		client.Method = method
		want := method == SecretPost || method == SecretBasic
		if ValidClients(origin, []Client{client}) != want {
			t.Errorf("unexpected individual registration decision for %q", method)
		}
	}
}

func TestSetupDirectoryIsSeparateFromIndividualConsent(t *testing.T) {
	shared := Client{ID: "shared", Name: "Shared", Redirect: "https://client.invalid/shared"}
	private := Client{ID: "individual", Name: "Personal", Redirect: "https://client.invalid/personal", Method: SecretPost, Unlisted: true}
	basic := Client{ID: "basic", Name: "Listed", Redirect: "https://client.invalid/shared-basic", Method: SecretBasic}
	all := []Client{shared, private, basic}
	listed := ListedClients(all)
	if len(listed) != 2 || listed[0] != shared || listed[1] != basic {
		t.Fatal("directory must only contain shared clients in registration order")
	}
	listed[0] = Client{}
	if all[0] != shared || all[1] != private || all[2] != basic {
		t.Fatal("directory changed the consent registry")
	}
	if empty := ListedClients([]Client{private}); empty == nil || len(empty) != 0 {
		t.Fatal("an empty directory must encode as an array")
	}
}
