package e2e

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const googleIssuer = "https://accounts.google.com"

// googleToken signs an identity token as Google does. The claims come after
// the defaults: an hour of life for a verified address.
func (p *Provider) googleToken(t T, claims Body) string {
	t.Helper()
	now := time.Now().Unix()
	token := ""
	for _, part := range []Body{
		{"alg": "RS256", "typ": "JWT", "kid": googleKeyID},
		Body{"iss": googleIssuer, "email_verified": true, "iat": now, "exp": now + 3600}.With(claims),
	} {
		raw, err := json.Marshal(part)
		if err != nil {
			t.Fatalf("identity token: %v", err)
		}
		token += base64.RawURLEncoding.EncodeToString(raw) + "."
	}
	token = token[:len(token)-1]
	sum := sha256.Sum256([]byte(token))
	signature, err := rsa.SignPKCS1v15(rand.Reader, p.googleKey, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("identity token: %v", err)
	}
	return token + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// googleAccount signs in with Google, comes back, and is refused every token
// that is not this person's fresh one.
func googleAccount(t T, target *Target) {
	c, provider := NewClient(t, target), target.Stack.Provider
	subject := hex.EncodeToString(randomBytes(t, 10))
	identity := func(nonce string) Body {
		return Body{"aud": GoogleAudience, "sub": subject, "email": "g-" + subject + "@test.invalid", "nonce": fmt.Sprintf("%x", sha256.Sum256([]byte(nonce)))}
	}
	proof := func(nonce string, claims Body) Body {
		return Body{"provider": "google", "id_token": provider.googleToken(t, identity(nonce).With(claims)), "nonce": nonce}
	}
	nonce := func() string { return hex.EncodeToString(randomBytes(t, 32)) }

	first := proof(nonce(), nil)
	created := c.Post("/v1/accounts/providers/login", first).Want(http.StatusOK).Is("created", true, "profile_complete", false)
	c.Post("/v1/accounts/providers/login", first).Refused(http.StatusUnauthorized, "account.oidc-nonce-reused")
	person := &Account{Client: c}
	person.adopt(created)
	person.Post("/v1/accounts/profile", person.Session()).Want(http.StatusOK).Is("account_id", person.ID, "has_account_key", false, "providers", []any{"google"})
	c.Post("/v1/accounts/providers/login", proof(nonce(), nil)).Want(http.StatusOK).Is("created", false, "account.account_id", person.ID)

	hour := time.Now().Unix() - 7200
	forged := proof(nonce(), nil)
	forged["id_token"] = forged["id_token"].(string)[:len(forged["id_token"].(string))-8] + "AAAAAAAA"
	for what, attempt := range map[string]Body{
		"another app's token": proof(nonce(), Body{"aud": "other.apps.example.invalid"}),
		"another issuer":      proof(nonce(), Body{"iss": "https://accounts.example.invalid"}),
		"an expired token":    proof(nonce(), Body{"iat": hour, "exp": hour + 3600}),
		"another nonce":       proof(nonce(), Body{"nonce": strings.Repeat("0", 64)}),
		"a forged signature":  forged,
	} {
		if answer := c.Post("/v1/accounts/providers/login", attempt); answer.Status != http.StatusUnauthorized {
			t.Errorf("%s signed in: %d %s", what, answer.Status, answer.Raw)
		}
	}

	// One Google identity belongs to one account, also after a link attempt.
	other := NewAccount(t, target, "")
	other.Post("/v1/accounts/providers/link-native", other.Session().With(proof(nonce(), nil))).Refused(http.StatusConflict, "account.link-cross-account-refused")
	subject = hex.EncodeToString(randomBytes(t, 10))
	other.Post("/v1/accounts/providers/link-native", other.Session().With(proof(nonce(), nil))).Want(http.StatusOK).Is("provider_link.provider", "google", "provider_link.subject", subject)
	c.Post("/v1/accounts/providers/login", proof(nonce(), nil)).Want(http.StatusOK).Is("created", false, "account.account_id", other.ID)

	// Nobody removes the only way into their account.
	person.Post("/v1/accounts/providers/unlink", person.Session().With(Body{"provider": "google"})).Refused(http.StatusConflict, "account.link-last-method-refused")
	person.Post("/v1/accounts/providers/list", person.Session()).Want(http.StatusOK).Is("providers.0.provider", "google")
}
