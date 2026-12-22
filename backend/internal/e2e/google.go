package e2e

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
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
