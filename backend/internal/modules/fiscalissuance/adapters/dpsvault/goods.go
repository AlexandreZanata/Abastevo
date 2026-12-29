package dpsvault

import (
	"fmt"
	"io"
	"log/slog"
)

// GoodsVault protects only restricted Sorriso NF-e model 55 artifacts.
// A private field keeps the DPS methods out of the public method set.
type GoodsVault struct{ ring *Vault }

func (GoodsVault) String() string                 { return "[private NF-e 55 vault]" }
func (v GoodsVault) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v GoodsVault) LogValue() slog.Value         { return slog.StringValue(v.String()) }
func (v GoodsVault) MarshalJSON() ([]byte, error) { return []byte(`"[private NF-e 55 vault]"`), nil }

// NewGoods follows New's key rules. The per-key seal limit covers all
// processes and artifact scopes combined. Retain old versions for recovery.
func NewGoods(active uint32, keys map[uint32][]byte) (*GoodsVault, error) {
	ring, err := New(active, keys)
	if err != nil {
		return nil, err
	}
	return &GoodsVault{ring: ring}, nil
}

// Seal binds one UNSIGNED, SIGNED, MATCHED, REJECTED or OBSERVED artifact to its reservation.
func (v *GoodsVault) Seal(org, operation, kind string, raw []byte) ([]byte, error) {
	if v == nil {
		return nil, ErrInvalid
	}
	return v.ring.seal(goodsScope, org, operation, kind, raw)
}

// Open recovers the original bytes for the same authorized reservation.
func (v *GoodsVault) Open(org, operation, kind string, box []byte) ([]byte, error) {
	if v == nil {
		return nil, ErrInvalid
	}
	return v.ring.open(goodsScope, org, operation, kind, box)
}
