package application

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/snapshot"
)

func TestFullEdition(t *testing.T) {
	full, err := readEdition(snapshot.Files, "")
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := OpenEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := snapshot.Files.ReadFile("data/manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		if len(full) != 0 || embedded("BR") != nil {
			t.Fatal("unexpected edition")
		}
		return
	}
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != snapshot.ReviewedManifest {
		t.Fatal("review the selected edition and its manifest pin", err)
	}
	// Iterate the response keys from the edition, including municipal
	// equivalents that are absent from third-party city directories.
	for key, body := range full {
		if len(body) == 0 || !bytes.Equal(body, embedded(key)) {
			t.Fatal("mismatched fleet response", key)
		}
	}
	if embedded("XX") != nil {
		t.Fatal("unexpected area")
	}
}

func BenchmarkOpenFleet(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		get, err := OpenEmbedded()
		if err != nil || len(get("BR")) == 0 {
			b.Fatal("cannot load the embedded edition", err)
		}
	}
}
