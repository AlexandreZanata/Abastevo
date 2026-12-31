package domain

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// B-BR-COIN-18: only the program, its review, the Premium that it pays and the
// owner's own data export (B-BR-COIN-20) read a coin. Trust, moderation,
// consensus, community and every ranking stay without a query of the coin
// tables and without an import of this module. A new reader fails here until
// somebody adds it on purpose.
func TestNobodyElseReadsACoin(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime caller unavailable")
	}
	backend := filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
	coin := regexp.MustCompile(`\b(coin_(accounts|installations|visits|ledger)|premium_coin_balances)\b|(modules|queries)/coins\b`)
	// The commands only wire the modules together, and the journeys act as a driver.
	readers := []string{
		"cmd/api/", "cmd/worker/", "db/queries/backoffice/coins.sql", "db/queries/coins/", "db/queries/subscription/coin_time.sql",
		"internal/e2e/coins.go", "internal/modules/coins/", "internal/platform/backoffice/",
		"internal/modules/privacy/adapters/account_export_sections.go",
		// The watch counts the rows that break a rule of the program and tells the owner.
		"internal/platform/modulehealth/contracts_revenue.go",
	}
	found := map[string]bool{}
	for _, root := range []string{"cmd", "db/queries", "internal"} {
		err := filepath.WalkDir(filepath.Join(backend, root), func(path string, entry fs.DirEntry, err error) error {
			source := strings.HasSuffix(path, ".sql") || strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
			if err != nil || entry.IsDir() || !source {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name, err := filepath.Rel(backend, path)
			if err != nil || !coin.Match(raw) {
				return err
			}
			name = filepath.ToSlash(name)
			reader := slices.IndexFunc(readers, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
			if reader < 0 {
				t.Errorf("%s reads a coin", name)
				return nil
			}
			found[readers[reader]] = true
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A list that no longer matches the tree would guard nothing.
	for _, reader := range readers {
		if !found[reader] {
			t.Errorf("%s no longer reads a coin", reader)
		}
	}
}
