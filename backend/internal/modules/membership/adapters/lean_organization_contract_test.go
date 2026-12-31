package adapters_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
)

// BR-IDN-008. What is stored is a hash under a key that only the server has: who copies the table cannot try codes
// against it. The key and the text are written again here, apart from the product.
// Chance has no model, so this one has no cases.
func TestLeanOrganizationInvitationHashNeedsTheServerSecret(t *testing.T) {
	const org, id = "7b0e2a54-0000-4000-8000-000000000301", "7b0e2a54-0000-4000-8000-000000000601"
	parsed, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	company, err := kernel.NewOrgScope(parsed)
	if err != nil {
		t.Fatal(err)
	}
	seal := func(key []byte, text string) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(text))
		return mac.Sum(nil)
	}
	servers := []string{"synthetic secret of the server 1", "synthetic secret of the server 2"}
	for i, server := range servers {
		create, err := adapters.InvitationSecretFactory([]byte(server))
		if err != nil {
			t.Fatal(err)
		}
		made, err := create(company, id)
		if err != nil {
			t.Fatal(err)
		}
		text := "invitation.verifier.v1:" + org + ":" + id + ":" + strings.TrimPrefix(made.Code, "AIN1."+id+".")
		under := func(secret string) string {
			return hex.EncodeToString(seal(seal([]byte(secret), "abastevo.enterprise.invitation.key.v1"), text))
		}
		if made.Verifier != under(server) {
			t.Fatal("what is stored is not the hash under the key of this server")
		}
		if plain := sha256.Sum256([]byte(text)); made.Verifier == hex.EncodeToString(plain[:]) ||
			made.Verifier == under(servers[1-i]) {
			t.Fatal("what is stored can be made without the secret of this server")
		}
	}
}
