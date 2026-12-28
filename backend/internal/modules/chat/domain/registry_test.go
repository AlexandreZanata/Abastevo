package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestAConfidentialRegistrationCannotFallBackToPublic(t *testing.T) {
	const issuer = "https://chat.invalid"
	client := Client{ID: "test", Name: "Test", Redirect: "https://client.invalid/callback", Method: SecretPost}
	public := Client{ID: "demo", Name: "Demo", Redirect: "https://another.invalid/callback"}
	clients := []Client{client, public}
	secret := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(secret))
	d := ClientDigest{ID: client.ID, SHA256: hex.EncodeToString(sum[:])}
	registry, ok := NewRegistry(issuer, clients, []ClientDigest{d})
	if !ok || !slices.Equal(registry.Methods(), []string{Public, SecretPost}) {
		t.Fatal("registration rejected")
	}
	if !registry.Authenticate(client.ID, SecretPost, secret) || !registry.Authenticate(public.ID, Public, "") {
		t.Fatal("registered credentials refused")
	}
	if registry.Authenticate(client.ID, Public, "") || registry.Authenticate(client.ID, SecretBasic, secret) ||
		registry.Authenticate(client.ID, SecretPost, secret+"x") || registry.Authenticate(client.ID, SecretPost, d.SHA256) ||
		registry.Authenticate(public.ID, SecretPost, secret) || registry.Authenticate(public.ID, Public, secret) ||
		registry.Authenticate("unknown", Public, "") {
		t.Fatal("unregistered or mismatched credentials")
	}
	for _, ds := range [][]ClientDigest{
		nil, {d, d},
		{{ID: client.ID, SHA256: "bad"}},
		{{ID: client.ID, SHA256: strings.Repeat("A", 64)}},
		{d, {ID: public.ID, SHA256: d.SHA256}},
		{{ID: "other", SHA256: d.SHA256}},
	} {
		if _, ok := NewRegistry(issuer, clients, ds); ok {
			t.Fatal("invalid registration accepted")
		}
	}
	public.Method = SecretBasic
	if _, ok := NewRegistry(issuer, []Client{client, public}, []ClientDigest{d, {ID: public.ID, SHA256: d.SHA256}}); ok {
		t.Fatal("shared secret allowed")
	}
	client.Method = "unregistered"
	if _, ok := NewRegistry(issuer, []Client{client}, []ClientDigest{d}); ok {
		t.Fatal("unrecognized client method accepted")
	}
}
