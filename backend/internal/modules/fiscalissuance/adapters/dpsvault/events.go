package dpsvault

import (
	"fmt"
	"io"
	"log/slog"
)

// EventVault protects the artifacts of the private event journal
// (B-BR-FIS-216). Its context differs from both invoice contexts.
type EventVault struct{ ring *Vault }

func (EventVault) String() string               { return "[private fiscal event vault]" }
func (v EventVault) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }
func (v EventVault) LogValue() slog.Value       { return slog.StringValue(v.String()) }
func (v EventVault) MarshalJSON() ([]byte, error) {
	return []byte(`"[private fiscal event vault]"`), nil
}

// NewEvents follows New's key rules. Retain old versions for recovery.
func NewEvents(active uint32, keys map[uint32][]byte) (*EventVault, error) {
	ring, err := New(active, keys)
	if err != nil {
		return nil, err
	}
	return &EventVault{ring: ring}, nil
}

// Seal binds one UNSIGNED, SIGNED, MATCHED, REJECTED or OBSERVED artifact to its event.
func (v *EventVault) Seal(org, operation, kind string, raw []byte) ([]byte, error) {
	if v == nil {
		return nil, ErrInvalid
	}
	return v.ring.seal(eventScope, org, operation, kind, raw)
}

// Open recovers the original bytes for the same event.
func (v *EventVault) Open(org, operation, kind string, box []byte) ([]byte, error) {
	if v == nil {
		return nil, ErrInvalid
	}
	return v.ring.open(eventScope, org, operation, kind, box)
}
