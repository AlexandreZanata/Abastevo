package prepared

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A changed byte keeps the length and the shape of the file, so only its hash can tell the difference.
func TestLeanVehiclesPreparedFilesAreHeldByTheirHash(t *testing.T) {
	manifest, entities, decisions := testManifest()
	raw, _ := json.Marshal(manifest)
	verified, err := VerifyManifest(raw, "charging-prepared-v1", "ocm-br-20261021-v1")
	if err != nil {
		t.Fatal(err)
	}
	load := func(entities, decisions []byte) (int, error) {
		b, err := LoadBatch(context.Background(), verified, entities, decisions, "ocm")
		return len(b.Entities), err
	}
	if n, err := load(entities, decisions); err != nil || n != 1 {
		t.Fatalf("the files as they were prepared: %d places, %v", n, err)
	}
	other := func(raw []byte, old, changed string) []byte {
		out := bytes.Replace(raw, []byte(old), []byte(changed), 1)
		if len(out) != len(raw) || bytes.Equal(out, raw) {
			t.Fatalf("%q was not changed for one of the same length", old)
		}
		return out
	}
	for name, files := range map[string][2][]byte{
		"a place in another country": {other(entities, `"BR"`, `"AR"`), decisions},
		"another reason to accept":   {entities, other(decisions, `"root":0`, `"root":1`)},
	} {
		if n, err := load(files[0], files[1]); err == nil || n != 0 {
			t.Errorf("%s was accepted, with %d places", name, n)
		}
	}
}

// The catalogue enters only with the exact bytes of the rights review and only under the open licence of its source.
func TestLeanVehiclesNationalRightsAreHeld(t *testing.T) {
	files, rights, manifest := nationalFixture(t)
	refused := func(rights, reason string) bool {
		_, err := VerifyNationalBundle(files, rights, manifest)
		return err != nil && strings.Contains(err.Error(), reason)
	}
	for name, change := range map[string][2]string{
		rightsFile:  {`"catalog_sites":1`, `"catalog_sites":2`},
		offerNotice: {`ODbL-1.0`, `ODbL-1.1`},
		offerData:   {`synthetic`, `synthetix`},
	} {
		kept := files[name].Data
		files[name].Data = bytes.Replace(kept, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(files[name].Data, kept) {
			t.Fatalf("%s was not changed", name)
		}
		if !refused(rights, "hash mismatch") {
			t.Errorf("%s with one other character was not refused by its hash", name)
		}
		files[name].Data = kept
	}
	if _, err := VerifyNationalBundle(files, rights, manifest); err != nil {
		t.Fatal(err)
	}

	// The same bundle, with every hash right, under a licence that nobody reviewed.
	notice := bytes.Replace(files[offerNotice].Data, []byte("ODbL-1.0"), []byte("Unknown."), 1)
	old, changed := sha256Hex(files[offerNotice].Data), sha256Hex(notice)
	receipt := bytes.Replace(files[rightsFile].Data, []byte(old), []byte(changed), 1)
	files[offerNotice].Data, files[rightsFile].Data = notice, receipt
	if !refused(sha256Hex(receipt), "terms refused") {
		t.Error("another licence was not refused by the terms")
	}
}
