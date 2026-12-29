// Package dpsvault protects the exact bytes of restricted Sorriso DPS, NF-e 55,
// NFC-e 65 and event artifacts. Callers supply an authorized operation and its organization.
package dpsvault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"

	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

const (
	maxArtifact = 1 << 20
	format      = 1
	headerLen   = 5 // format byte followed by a big-endian uint32 key version
	dpsScope    = "abastevo/fiscal/sorriso-mt/dps/env2/v1"
	goodsScope  = "abastevo/fiscal/sorriso-mt/nfe55/env2/v1"
	retailScope = "abastevo/fiscal/sorriso-mt/nfce65/env2/v1"
	eventScope  = "abastevo/fiscal/sorriso-mt/nfe-event/env2/v1"
)

// ErrInvalid deliberately discloses no key version, input or failure detail.
var ErrInvalid = errors.New("dpsvault: invalid configuration or artifact")

// Vault is the DPS vault. It is immutable and safe for concurrent use.
type Vault struct {
	active uint32
	keys   map[uint32]cipher.AEAD
}

func (Vault) String() string                 { return "[private DPS vault]" }
func (v Vault) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v Vault) LogValue() slog.Value         { return slog.StringValue(v.String()) }
func (v Vault) MarshalJSON() ([]byte, error) { return []byte(`"[private DPS vault]"`), nil }

// New accepts distinct, nonzero AES-256 keys. Keep prior versions for reads.
// The key owner must rotate before 2^32 seals per key across all processes.
func New(active uint32, keys map[uint32][]byte) (*Vault, error) {
	if active == 0 || keys[active] == nil {
		return nil, ErrInvalid
	}
	v := &Vault{active: active, keys: make(map[uint32]cipher.AEAD, len(keys))}
	seen := make(map[[sha256.Size]byte]bool, len(keys))
	for version, key := range keys {
		if version == 0 || len(key) != 32 || [32]byte(key) == [32]byte{} {
			return nil, ErrInvalid
		}
		id := sha256.Sum256(key)
		if seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, ErrInvalid
		}
		gcm, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, ErrInvalid
		}
		v.keys[version] = gcm
	}
	return v, nil
}

// The fixed scope, canonical UUIDs and literal kind cannot contain NUL.
// Authenticate the entire header too, separately from key selection.
func associatedData(scope, org, operation, kind string, header []byte) []byte {
	shared := kind == "UNSIGNED" || kind == "SIGNED" || kind == "OBSERVED"
	dps := scope == dpsScope && (shared || kind == "NFSE" || kind == "REJECTION")
	goods := (scope == goodsScope || scope == retailScope || scope == eventScope) && (shared || kind == "MATCHED" || kind == "REJECTED")
	if (!dps && !goods) || !audit.ValidID(org) || !audit.ValidID(operation) {
		return nil
	}
	return append([]byte(scope+"\x00"+org+"\x00"+operation+"\x00"+kind+"\x00"), header...)
}

// Seal writes the v1 header followed by the random nonce, ciphertext and tag.
func (v *Vault) Seal(org, operation, kind string, raw []byte) ([]byte, error) {
	return v.seal(dpsScope, org, operation, kind, raw)
}

func (v *Vault) seal(scope, org, operation, kind string, raw []byte) ([]byte, error) {
	if v == nil || len(raw) == 0 || len(raw) > maxArtifact {
		return nil, ErrInvalid
	}
	gcm := v.keys[v.active]
	if gcm == nil {
		return nil, ErrInvalid
	}
	header := [headerLen]byte{format}
	binary.BigEndian.PutUint32(header[1:], v.active)
	aad := associatedData(scope, org, operation, kind, header[:])
	if aad == nil {
		return nil, ErrInvalid
	}
	return gcm.Seal(header[:], nil, raw, aad), nil
}

// Open only releases authenticated plaintext in a fresh buffer.
func (v *Vault) Open(org, operation, kind string, box []byte) ([]byte, error) {
	return v.open(dpsScope, org, operation, kind, box)
}

func (v *Vault) open(scope, org, operation, kind string, box []byte) ([]byte, error) {
	if v == nil || len(box) < headerLen || box[0] != format {
		return nil, ErrInvalid
	}
	header, body := box[:headerLen], box[headerLen:]
	gcm := v.keys[binary.BigEndian.Uint32(header[1:])]
	if gcm == nil || len(body) <= gcm.Overhead() || len(body) > maxArtifact+gcm.Overhead() {
		return nil, ErrInvalid
	}
	aad := associatedData(scope, org, operation, kind, header)
	if aad == nil {
		return nil, ErrInvalid
	}
	raw, err := gcm.Open(nil, nil, body, aad)
	if err != nil {
		return nil, ErrInvalid
	}
	return raw, nil
}
