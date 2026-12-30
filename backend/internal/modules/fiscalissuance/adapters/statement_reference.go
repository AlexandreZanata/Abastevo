package adapters

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// WithStatementSecret derives a separate reference key for this store
// (B-BR-FIS-284). Keep the key and its parent out of diagnostics.
func (s Store) WithStatementSecret(secret []byte) Store {
	s.statementMAC = nil
	if len(secret) < sha256.Size {
		return s
	}
	derive := hmac.New(sha256.New, secret)
	derive.Write([]byte("abastevo/fiscal/statement/v2"))
	key := derive.Sum(nil)
	s.statementMAC = func(org, reference string) string {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(org + ":" + reference))
		return hex.EncodeToString(mac.Sum(nil))
	}
	return s
}

type statementReference struct{ current, legacy string }

func (statementReference) String() string     { return "[private fiscal reference]" }
func (r statementReference) GoString() string { return r.String() }

// Only current can be stored on a new payment. The old value lets us
// recognize synthetic evidence written before the introduction of HMAC.
func (s Store) statementDigests(org, reference string) (statementReference, error) {
	if s.statementMAC == nil {
		return statementReference{}, app.ErrUnavailable
	}
	old := sha256.Sum256([]byte("fiscal.statement.v1:" + org + ":" + reference))
	return statementReference{current: s.statementMAC(org, reference), legacy: hex.EncodeToString(old[:])}, nil
}

// statementBinding permits a second receipt comparison only on a conflict.
// The legacy binding is never used to create an audit record.
type statementBinding struct{ current, legacy any }
