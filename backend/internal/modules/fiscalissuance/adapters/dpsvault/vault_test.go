package dpsvault_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
)

// B-BR-FIS-035: only an authenticated, same-scope Sorriso environment 2
// artifact may be restored, including an old version after key rotation.
const (
	org   = "7b0e2a54-0000-4000-8000-000000000001"
	op    = "7b0e2a54-0000-4000-8000-000000000002"
	other = "7b0e2a54-0000-4000-8000-000000000003"
	zero  = "00000000-0000-0000-0000-000000000000"
)

func key(n byte) []byte { return bytes.Repeat([]byte{n}, 32) }

func vault(t *testing.T, active uint32, keys map[uint32][]byte) *dpsvault.Vault {
	t.Helper()
	v, err := dpsvault.New(active, keys)
	if err != nil || v == nil {
		t.Fatal("valid synthetic key ring rejected")
	}
	return v
}

func rejected(t *testing.T, out []byte, err error) {
	t.Helper()
	if out != nil || err != dpsvault.ErrInvalid {
		t.Fatal("expected a closed failure")
	}
}

func TestBadKeyRing(t *testing.T) {
	for _, keys := range []map[uint32][]byte{
		nil, {}, {2: key(2)}, {1: nil}, {1: key(0)}, {1: key(1)[:16]}, {1: key(1)[:24]},
		{1: make([]byte, 33)}, {1: key(1), 0: key(2)}, {1: key(1), 2: key(0)}, {1: key(1), 2: key(1)},
		{1: key(1), 2: key(2)[:31]},
	} {
		if v, err := dpsvault.New(1, keys); v != nil || err != dpsvault.ErrInvalid {
			t.Fatal("invalid configuration accepted")
		}
	}
	if v, err := dpsvault.New(0, map[uint32][]byte{0: key(2)}); v != nil || err != dpsvault.ErrInvalid {
		t.Fatal("zero active version")
	}
	for _, v := range []*dpsvault.Vault{nil, {}} {
		out, err := v.Seal(org, op, "SIGNED", []byte("x"))
		rejected(t, out, err)
		out, err = v.Open(org, op, "SIGNED", make([]byte, 40))
		rejected(t, out, err)
	}
}

func TestKindsAndExactArtifactLimits(t *testing.T) {
	v := vault(t, 1, map[uint32][]byte{1: key(1)})
	for _, kind := range []string{"UNSIGNED", "SIGNED", "NFSE", "REJECTION"} {
		for _, size := range []int{1, 1 << 20} {
			raw := bytes.Repeat([]byte{0xff}, size)
			box, err := v.Seal(org, op, kind, raw)
			if err != nil || len(box) != size+33 || box[0] != 1 || binary.BigEndian.Uint32(box[1:5]) != 1 {
				t.Fatal("incorrect envelope")
			}
			out, err := v.Open(org, op, kind, box)
			if err != nil || !bytes.Equal(out, raw) {
				t.Fatal("binary artifact not restored")
			}
		}
	}
	for _, raw := range [][]byte{nil, {}, make([]byte, (1<<20)+1)} {
		out, err := v.Seal(org, op, "SIGNED", raw)
		rejected(t, out, err)
	}
}

func TestScopeAndCorruption(t *testing.T) {
	v := vault(t, 11, map[uint32][]byte{11: key(11)})
	raw := []byte("synthetic-artifact")
	box, err := v.Seal(org, op, "SIGNED", raw)
	if err != nil || bytes.Contains(box, raw) {
		t.Fatal("invalid protected artifact")
	}
	saved := bytes.Clone(box)
	for _, scope := range [][3]string{{other, op, "SIGNED"}, {org, other, "SIGNED"}, {op, org, "SIGNED"}, {org, op, "UNSIGNED"}, {org, op, "NFSE"}, {org, op, "REJECTION"}} {
		out, err := v.Open(scope[0], scope[1], scope[2], box)
		rejected(t, out, err)
	}
	for _, scope := range [][3]string{
		{zero, op, "SIGNED"}, {org, zero, "SIGNED"}, {strings.ToUpper(org), op, "SIGNED"}, {org, strings.ToUpper(op), "SIGNED"},
		{"", op, "SIGNED"}, {org, "x", "SIGNED"}, {org, op, ""}, {org, op, "signed"}, {org, op, "SIGNED "}, {org, op, "SIGNED\x00"}, {org, op, "NFE"},
	} {
		out, err := v.Seal(scope[0], scope[1], scope[2], raw)
		rejected(t, out, err)
		out, err = v.Open(scope[0], scope[1], scope[2], box)
		rejected(t, out, err)
	}
	for i := range box {
		bad := bytes.Clone(box)
		bad[i] ^= 1
		out, err := v.Open(org, op, "SIGNED", bad)
		rejected(t, out, err)
		out, err = v.Open(org, op, "SIGNED", box[:i])
		rejected(t, out, err)
	}
	out, err := v.Open(org, op, "SIGNED", append(bytes.Clone(box), 0))
	rejected(t, out, err)
	if !bytes.Equal(saved, box) {
		t.Fatal("caller envelope modified")
	}
}

func TestRotationAndAuthenticatedVersion(t *testing.T) {
	const next = uint32(0xfedcba98)
	keys := map[uint32][]byte{1: key(1)}
	old := vault(t, 1, keys)
	raw := []byte("synthetic")
	box, err := old.Seal(org, op, "NFSE", raw)
	if err != nil {
		t.Fatal("initial sealing")
	}
	keys[next] = key(2)
	rotated := vault(t, next, keys)
	clear(keys[1])
	clear(keys[next])
	clear(keys)
	if out, err := rotated.Open(org, op, "NFSE", box); err != nil || !bytes.Equal(raw, out) {
		t.Fatal("rotated vault lost old version")
	}
	current, err := rotated.Seal(org, op, "NFSE", raw)
	if err != nil || binary.BigEndian.Uint32(current[1:5]) != next {
		t.Fatal("did not select active version")
	}
	fresh := vault(t, next, map[uint32][]byte{next: key(2)})
	if out, err := fresh.Open(org, op, "NFSE", current); err != nil || !bytes.Equal(raw, out) {
		t.Fatal("caller key material retained")
	}
	out, err := fresh.Open(org, op, "NFSE", box)
	rejected(t, out, err)
	out, err = old.Open(org, op, "NFSE", current)
	rejected(t, out, err)
	// Reassign the same key bytes in a different process. The header itself
	// must still be authenticated independently of looking up the key.
	binary.BigEndian.PutUint32(box[1:5], next)
	relabelled := vault(t, next, map[uint32][]byte{next: key(1)})
	out, err = relabelled.Open(org, op, "NFSE", box)
	rejected(t, out, err)
}

func TestRestrictedWireFormat(t *testing.T) {
	v := vault(t, 2, map[uint32][]byte{2: key(2)})
	header := []byte{1, 0, 0, 0, 2}
	block, err := aes.NewCipher(key(2))
	if err != nil {
		t.Fatal("synthetic AES")
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal("synthetic GCM")
	}
	for _, tc := range []struct {
		scope string
		size  int
		ok    bool
	}{
		{"abastevo/fiscal/sorriso-mt/dps/env2/v1", 5, true},
		{"abastevo/fiscal/sorriso-mt/dps/env1/v1", 5, false},
		{"abastevo/fiscal/sorriso-mt/dps/env2/v2", 5, false},
		{"abastevo/fiscal/sorriso-mt/dps/env2/v1", 0, false},
		{"abastevo/fiscal/sorriso-mt/dps/env2/v1", (1 << 20) + 1, false},
	} {
		aad := append([]byte(tc.scope+"\x00"+org+"\x00"+op+"\x00REJECTION\x00"), header...)
		raw := make([]byte, tc.size)
		box := gcm.Seal(bytes.Clone(header), nil, raw, aad)
		out, err := v.Open(org, op, "REJECTION", box)
		if !tc.ok {
			rejected(t, out, err)
		} else if err != nil || !bytes.Equal(out, raw) {
			t.Fatal("incompatible envelope")
		}
	}
}

func TestConcurrentSealingAndRedaction(t *testing.T) {
	v := vault(t, 1, map[uint32][]byte{1: key(1)})
	const mask = "[private DPS vault]"
	for _, value := range []any{v, *v} {
		for _, format := range []string{"%s", "%+v", "%#v", "%x"} {
			if fmt.Sprintf(format, value) != mask {
				t.Fatal("diagnostic exposed vault state")
			}
		}
		encoded, err := json.Marshal(value)
		if err != nil || string(encoded) != `"`+mask+`"` || slog.AnyValue(value).Resolve().String() != mask {
			t.Fatal("serialized vault state")
		}
	}
	raw := []byte("same synthetic artifact")
	var wg sync.WaitGroup
	var nonces sync.Map
	for range 64 {
		wg.Go(func() {
			box, err := v.Seal(org, op, "SIGNED", raw)
			if err != nil || len(box) != len(raw)+33 {
				t.Error("seal failed")
				return
			}
			if _, seen := nonces.LoadOrStore(string(box[5:17]), true); seen {
				t.Error("repeated nonce")
			}
			out, err := v.Open(org, op, "SIGNED", box)
			if err != nil || !bytes.Equal(raw, out) {
				t.Error("restore failed")
			}
			clear(out)
			if out, err = v.Open(org, op, "SIGNED", box); err != nil || !bytes.Equal(raw, out) {
				t.Error("plaintext aliases ciphertext")
			}
		})
	}
	wg.Wait()
}
