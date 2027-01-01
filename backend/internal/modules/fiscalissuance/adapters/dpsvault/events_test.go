package dpsvault_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
)

// B-BR-FIS-216. The same key, organization, operation and artifact name never
// move a record between the event journal and an invoice journal.
func TestEventVaultIsolation(t *testing.T) {
	keys := map[uint32][]byte{1: key(9)}
	events, err := dpsvault.NewEvents(1, keys)
	if err != nil {
		t.Fatal(err)
	}
	goods, dps := goodsVault(t, 1, keys), vault(t, 1, keys)
	raw := []byte("synthetic artifact")
	for _, kind := range []string{"UNSIGNED", "SIGNED", "MATCHED", "REJECTED", "OBSERVED"} {
		box, err := events.Seal(org, op, kind, raw)
		if err != nil || bytes.Contains(box, raw) {
			t.Fatal("event not sealed", kind)
		}
		if out, err := events.Open(org, op, kind, box); err != nil || !bytes.Equal(out, raw) {
			t.Fatal("event not recovered", kind)
		}
		for _, open := range []func(string, string, string, []byte) ([]byte, error){goods.Open, goods.ForModel("65").Open, dps.Open} {
			out, err := open(org, op, kind, box)
			rejected(t, out, err)
		}
		for _, target := range [][3]string{{other, op, kind}, {org, other, kind}, {org, op, "NFSE"}} {
			out, err := events.Open(target[0], target[1], target[2], box)
			rejected(t, out, err)
		}
		for _, seal := range []func(string, string, string, []byte) ([]byte, error){goods.Seal, goods.ForModel("65").Seal} {
			box, err := seal(org, op, kind, raw)
			if err != nil {
				t.Fatal(err)
			}
			out, err := events.Open(org, op, kind, box)
			rejected(t, out, err)
		}
	}
	out, err := events.Seal(org, op, "NFSE", raw)
	rejected(t, out, err)
	var none *dpsvault.EventVault
	out, err = none.Seal(org, op, "SIGNED", raw)
	rejected(t, out, err)
	out, err = none.Open(org, op, "SIGNED", raw)
	rejected(t, out, err)
	if v, err := dpsvault.NewEvents(2, keys); v != nil || err != dpsvault.ErrInvalid {
		t.Error("a missing active key was accepted")
	}
	doc, err := json.Marshal(events)
	if text := string(doc) + fmt.Sprintf("%v %+v %#v", events, *events, events); err != nil || strings.Contains(text, "ring") {
		t.Error("vault detail exposed")
	}
}
