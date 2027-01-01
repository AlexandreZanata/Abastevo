package adapters

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-284. Reopening the workspace with the same secret must reproduce
// the stored key. A different company or deployment must not match it.
func TestStatementReferences(t *testing.T) {
	const ref = "SYNTHETIC-2840"
	for _, s := range []Store{{}, Store{}.WithStatementSecret(nil), Store{}.WithStatementSecret(make([]byte, 31))} {
		if pair, err := s.statementDigests("a", ref); err != app.ErrUnavailable || pair != (statementReference{}) {
			t.Fatal("missing reference key did not fail closed")
		}
	}
	key := bytes.Repeat([]byte{1}, 32)
	store := Store{}.WithStatementSecret(key)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("abastevo/fiscal/statement/v2"))
	tag := hmac.New(sha256.New, mac.Sum(nil))
	tag.Write([]byte("a:" + ref))
	legacy := sha256.Sum256([]byte("fiscal.statement.v1:a:" + ref))
	first, err := store.statementDigests("a", ref)
	if err != nil || first.current != hex.EncodeToString(tag.Sum(nil)) || first.legacy != hex.EncodeToString(legacy[:]) || first.current == first.legacy {
		t.Fatal("unexpected reference representation")
	}
	key[0]++
	again, _ := store.statementDigests("a", ref)
	other, _ := store.statementDigests("b", ref)
	rotated, _ := Store{}.WithStatementSecret(key).statementDigests("a", ref)
	if again != first || other.current == first.current || rotated.current == first.current || rotated.legacy != first.legacy {
		t.Fatal("shared or mutable reference key")
	}
}
