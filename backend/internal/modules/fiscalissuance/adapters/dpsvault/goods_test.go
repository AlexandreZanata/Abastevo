package dpsvault_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
)

func goodsVault(t *testing.T, active uint32, keys map[uint32][]byte) *dpsvault.GoodsVault {
	t.Helper()
	v, err := dpsvault.NewGoods(active, keys)
	if err != nil || v == nil {
		t.Fatal("valid synthetic goods key ring rejected")
	}
	return v
}

// B-BR-FIS-039. Even shared key bytes, UUIDs and artifact names cannot
// turn a restricted model 55 reservation into a DPS reservation or vice versa.
func TestGoodsVaultIsolation(t *testing.T) {
	keys := map[uint32][]byte{1: key(9)}
	dps, goods := vault(t, 1, keys), goodsVault(t, 1, keys)
	if reflect.TypeOf(goods).ConvertibleTo(reflect.TypeOf(dps)) ||
		reflect.TypeOf(*goods).ConvertibleTo(reflect.TypeOf(*dps)) {
		t.Fatal("vault types allow cross-model conversion")
	}
	raw := []byte("synthetic artifact")
	for _, kind := range []string{"UNSIGNED", "SIGNED", "MATCHED", "REJECTED", "OBSERVED"} {
		box, err := goods.Seal(org, op, kind, raw)
		if err != nil || bytes.Contains(box, raw) {
			t.Fatal("seal goods")
		}
		for _, target := range [][3]string{
			{other, op, kind}, {org, other, kind}, {op, org, kind},
			{org, op, "SIGNED"}, {org, op, "UNSIGNED"}, {org, op, "MATCHED"},
			{org, op, "REJECTED"}, {org, op, "OBSERVED"},
		} {
			if target == [3]string{org, op, kind} {
				continue
			}
			out, err := goods.Open(target[0], target[1], target[2], box)
			rejected(t, out, err)
		}
		out, err := dps.Open(org, op, kind, box)
		rejected(t, out, err)
		if kind == "MATCHED" || kind == "REJECTED" {
			out, err = dps.Seal(org, op, kind, raw)
			rejected(t, out, err)
			continue
		}
		old, err := dps.Seal(org, op, kind, raw)
		if err != nil {
			t.Fatal("seal DPS")
		}
		out, err = goods.Open(org, op, kind, old)
		rejected(t, out, err)
	}
}

func TestGoodsVaultInvalidInputAndTampering(t *testing.T) {
	for _, keys := range []map[uint32][]byte{
		nil, {1: key(0)}, {1: key(1)[:31]}, {2: key(2)}, {1: key(1), 2: key(1)}, {1: key(1), 0: key(2)},
	} {
		if v, err := dpsvault.NewGoods(1, keys); err != dpsvault.ErrInvalid || v != nil {
			t.Fatal("invalid key ring")
		}
	}
	v := goodsVault(t, 7, map[uint32][]byte{7: key(7)})
	raw := []byte("synthetic evidence")
	box, err := v.Seal(org, op, "MATCHED", raw)
	if err != nil {
		t.Fatal("seal evidence")
	}
	for _, invalid := range []*dpsvault.GoodsVault{nil, {}} {
		out, err := invalid.Seal(org, op, "MATCHED", raw)
		rejected(t, out, err)
		out, err = invalid.Open(org, op, "MATCHED", box)
		rejected(t, out, err)
	}
	for _, target := range [][3]string{
		{zero, op, "SIGNED"}, {org, zero, "SIGNED"}, {strings.ToUpper(org), op, "SIGNED"},
		{org, strings.ToUpper(op), "SIGNED"}, {org, op, ""}, {org, op, "matched"}, {org, op, "MATCHED\x00"},
		{org, op, "NFSE"}, {org, op, "REJECTION"}, {org, op, "NFE"},
	} {
		out, err := v.Seal(target[0], target[1], target[2], raw)
		rejected(t, out, err)
		out, err = v.Open(target[0], target[1], target[2], box)
		rejected(t, out, err)
	}
	for i := range box {
		bad := bytes.Clone(box)
		bad[i] ^= 1
		out, err := v.Open(org, op, "MATCHED", bad)
		rejected(t, out, err)
		out, err = v.Open(org, op, "MATCHED", box[:i])
		rejected(t, out, err)
	}
	out, err := v.Open(org, op, "MATCHED", append(bytes.Clone(box), 0))
	rejected(t, out, err)
}

// Construct each v1 envelope independently of both vault implementations.
func TestGoodsVaultFormatAndDPSCompatibility(t *testing.T) {
	keys := map[uint32][]byte{2: key(2)}
	goods, dps := goodsVault(t, 2, keys), vault(t, 2, keys)
	block, err := aes.NewCipher(keys[2])
	if err != nil {
		t.Fatal("synthetic AES")
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal("synthetic GCM")
	}
	const (
		dpsV1   = "abastevo/fiscal/sorriso-mt/dps/env2/v1"
		goodsV1 = "abastevo/fiscal/sorriso-mt/nfe55/env2/v1"
	)
	header := []byte{1, 0, 0, 0, 2}
	aad := func(scope, kind string) []byte {
		return append([]byte(scope+"\x00"+org+"\x00"+op+"\x00"+kind+"\x00"), header...)
	}
	envelope := func(scope, kind string, raw []byte) []byte {
		return gcm.Seal(bytes.Clone(header), nil, raw, aad(scope, kind))
	}
	for _, kind := range []string{"UNSIGNED", "SIGNED", "REJECTION", "NFSE"} {
		raw := []byte("synthetic legacy bytes")
		out, err := dps.Open(org, op, kind, envelope(dpsV1, kind, raw))
		if err != nil || !bytes.Equal(raw, out) {
			t.Fatal("DPS v1 compatibility")
		}
		box, err := dps.Seal(org, op, kind, raw)
		if err != nil || len(box) != len(raw)+33 || !bytes.HasPrefix(box, header) {
			t.Fatal("DPS v1 header changed")
		}
		out, err = gcm.Open(nil, nil, box[len(header):], aad(dpsV1, kind))
		if err != nil || !bytes.Equal(raw, out) {
			t.Fatal("DPS v1 reader could not recover the artifact")
		}
	}
	for _, kind := range []string{"UNSIGNED", "SIGNED", "MATCHED"} {
		for _, n := range []int{0, 1, 1 << 20, (1 << 20) + 1} {
			raw := bytes.Repeat([]byte{0xff}, n)
			box, sealErr := goods.Seal(org, op, kind, raw)
			out, openErr := goods.Open(org, op, kind, envelope(goodsV1, kind, raw))
			if n == 0 || n > 1<<20 {
				rejected(t, box, sealErr)
				rejected(t, out, openErr)
			} else if sealErr != nil || len(box) != n+33 || !bytes.HasPrefix(box, header) || openErr != nil || !bytes.Equal(out, raw) {
				t.Fatal("invalid model 55 wire format")
			}
		}
	}
	for _, scope := range []string{dpsV1, "abastevo/fiscal/sorriso-mt/nfe65/env2/v1", "abastevo/fiscal/sorriso-mt/nfe55/env1/v1", "abastevo/fiscal/sorriso-mt/nfe55/env2/v2"} {
		out, err := goods.Open(org, op, "MATCHED", envelope(scope, "MATCHED", []byte("synthetic")))
		rejected(t, out, err)
	}
}

func TestGoodsVaultRotationAndRecovery(t *testing.T) {
	keys := map[uint32][]byte{1: key(1)}
	old := goodsVault(t, 1, keys)
	raw := []byte("synthetic signed bytes")
	box, err := old.Seal(org, op, "SIGNED", raw)
	if err != nil {
		t.Fatal("legacy goods artifact")
	}
	keys[2] = key(2)
	rotated := goodsVault(t, 2, keys)
	clear(keys[1])
	clear(keys[2])
	clear(keys)
	for range 2 {
		out, err := rotated.Open(org, op, "SIGNED", box)
		if err != nil || !bytes.Equal(out, raw) {
			t.Fatal("lost signed bytes on recovery")
		}
		clear(out)
	}
	next, err := rotated.Seal(org, op, "SIGNED", raw)
	if err != nil || binary.BigEndian.Uint32(next[1:5]) != 2 {
		t.Fatal("rotation")
	}
	current := goodsVault(t, 2, map[uint32][]byte{2: key(2)})
	if out, err := current.Open(org, op, "SIGNED", next); err != nil || !bytes.Equal(raw, out) {
		t.Fatal("caller key retained")
	}
	out, err := current.Open(org, op, "SIGNED", box)
	rejected(t, out, err)
	binary.BigEndian.PutUint32(box[1:5], 2)
	renumbered := goodsVault(t, 2, map[uint32][]byte{2: key(1)})
	out, err = renumbered.Open(org, op, "SIGNED", box)
	rejected(t, out, err)
}

func TestConcurrentGoodsVaultAndRedaction(t *testing.T) {
	v := goodsVault(t, 1, map[uint32][]byte{1: key(1)})
	const mask = "[private NF-e 55 vault]"
	for _, value := range []any{v, *v} {
		raw, err := json.Marshal(value)
		if err != nil || string(raw) != `"`+mask+`"` || slog.AnyValue(value).Resolve().String() != mask {
			t.Fatal("serialized goods keys")
		}
		for _, format := range []string{"%s", "%#v", "%+v", "%x"} {
			if fmt.Sprintf(format, value) != mask {
				t.Fatal("diagnostics disclosed goods keys")
			}
		}
	}
	var wg sync.WaitGroup
	var nonces sync.Map
	raw := []byte("synthetic signed bytes")
	for range 64 {
		wg.Go(func() {
			box, err := v.Seal(org, op, "SIGNED", raw)
			if err != nil || len(box) != len(raw)+33 {
				t.Error("concurrent seal")
				return
			}
			if _, seen := nonces.LoadOrStore(string(box[5:17]), true); seen {
				t.Error("nonce repeated")
			}
			out, err := v.Open(org, op, "SIGNED", box)
			if err != nil || !bytes.Equal(out, raw) {
				t.Error("concurrent open")
			}
		})
	}
	wg.Wait()
}

// B-BR-FIS-211. The key ring is shared, the authenticated context is not.
// The default context stays the published one of model 55.
func TestGoodsVaultSeparatesModels(t *testing.T) {
	v := goodsVault(t, 1, map[uint32][]byte{1: key(9)})
	raw := []byte("synthetic artifact")
	for _, model := range []string{"", "57", "NFSE", "65\x00"} {
		if v.ForModel(model) != nil {
			t.Fatal("unknown model received a vault")
		}
	}
	if (*dpsvault.GoodsVault)(nil).ForModel("65") != nil {
		t.Fatal("missing ring received a context")
	}
	for _, kind := range []string{"UNSIGNED", "SIGNED", "MATCHED", "REJECTED", "OBSERVED"} {
		invoice, err := v.Seal(org, op, kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		retail, err := v.ForModel("65").Seal(org, op, kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := v.ForModel("55").Open(org, op, kind, invoice); err != nil || !bytes.Equal(out, raw) {
			t.Fatal("published 55 context changed", err)
		}
		if out, err := v.ForModel("65").Open(org, op, kind, retail); err != nil || !bytes.Equal(out, raw) {
			t.Fatal("65 context", err)
		}
		out, err := v.ForModel("65").Open(org, op, kind, invoice)
		rejected(t, out, err)
		out, err = v.Open(org, op, kind, retail)
		rejected(t, out, err)
	}
}
