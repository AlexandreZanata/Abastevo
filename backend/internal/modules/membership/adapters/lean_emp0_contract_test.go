package adapters_test

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
)

// B-BR-EMP-75. The parts of an invitation code that need no database: chance has
// no model, so this one has no cases.
func TestInvitationCodeHas256RandomBitsAndOnlyAKeyedHashIsKept(t *testing.T) {
	scope := func(id string) kernel.OrgScope {
		org, err := kernel.ParseOrgID(id)
		if err != nil {
			t.Fatal(err)
		}
		scope, err := kernel.NewOrgScope(org)
		if err != nil {
			t.Fatal(err)
		}
		return scope
	}
	const id, other = "7b0e2a54-0000-4000-8000-000000000601", "7b0e2a54-0000-4000-8000-000000000602"
	company := scope("7b0e2a54-0000-4000-8000-000000000301")
	create, err := adapters.InvitationSecretFactory([]byte("synthetic secret of the server 1"))
	if err != nil {
		t.Fatal(err)
	}
	codes, hashes := map[string]bool{}, map[string]bool{}
	ones := make([]int, 256)
	const rounds = 200
	for range rounds {
		made, err := create(company, id)
		if err != nil {
			t.Fatal(err)
		}
		secret, ok := strings.CutPrefix(made.Code, "AIN1."+id+".")
		raw, err := base64.RawURLEncoding.DecodeString(secret)
		if !ok || err != nil || len(raw) != 32 {
			t.Fatal("the code does not carry 256 bits", len(raw), err)
		}
		hash, err := hex.DecodeString(made.Verifier)
		if err != nil || len(hash) != 32 || strings.Contains(made.Verifier, hex.EncodeToString(raw)) {
			t.Fatal("what is kept gives the code back")
		}
		codes[made.Code], hashes[made.Verifier] = true, true
		for bit := range ones {
			ones[bit] += int(raw[bit/8] >> (bit % 8) & 1)
		}
	}
	if len(codes) != rounds || len(hashes) != rounds {
		t.Fatal("a code came twice", len(codes), len(hashes))
	}
	// A bit that never changes was not drawn: by chance, less than once in 2^190 runs.
	for bit, n := range ones {
		if n == 0 || n == rounds {
			t.Fatal("this bit is fixed", bit)
		}
	}
	if _, err := adapters.InvitationSecretFactory([]byte("short")); err == nil {
		t.Fatal("a short server secret was accepted")
	}
	if _, err := create(kernel.OrgScope{}, id); err == nil {
		t.Fatal("a code without a company was made")
	}
	if _, err := create(company, strings.ToUpper(other)); err == nil {
		t.Fatal("a code with an identifier in another form was made")
	}
}
