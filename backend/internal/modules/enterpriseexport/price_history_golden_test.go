package enterpriseexport

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden manifest")

// assertExportWithoutHistory compares a fixture export with the one made before
// the price history existed. The manifest holds the digest of every file.
func assertExportWithoutHistory(t *testing.T, output string) {
	t.Helper()
	golden := filepath.Join("testdata", "manifest-without-price-history.json")
	got, err := os.ReadFile(filepath.Join(output, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if *updateGolden {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("manifest changed:\n%s", got)
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"manifest.json", "prices.jsonl", "revisions.jsonl", "stations.jsonl"}) {
		t.Errorf("files = %v", names)
	}
}

func TestExportWithoutPriceHistoryKeepsItsBytes(t *testing.T) {
	output := filepath.Join(t.TempDir(), "snapshot")
	buildFixture(t, output, time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	assertExportWithoutHistory(t, output)
}
