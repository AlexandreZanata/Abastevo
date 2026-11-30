package migrate

import (
	"io/fs"
	"sync/atomic"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// countingFS counts file reads so a test can prove when the embedded chain
// is read.
type countingFS struct {
	fs.FS
	reads atomic.Int64
}

func (c *countingFS) Open(name string) (fs.File, error) {
	c.reads.Add(1)
	return c.FS.Open(name)
}

func fullLedger(t testing.TB, files fs.FS) map[string]string {
	t.Helper()
	chain, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	recorded := make(map[string]string, len(chain))
	for _, m := range chain {
		recorded[m.version] = m.checksum
	}
	return recorded
}

func TestCheckerReadsTheChainOnceAndKeepsNoSQL(t *testing.T) {
	files := &countingFS{FS: dbmigrations.Files}
	checker, err := NewChecker(files)
	if err != nil {
		t.Fatal(err)
	}
	afterStartup := files.reads.Load()
	if afterStartup == 0 {
		t.Fatal("checker did not read the embedded chain at startup")
	}
	recorded := fullLedger(t, dbmigrations.Files)
	for i := 0; i < 20; i++ {
		if err := checker.verify(recorded); err != nil {
			t.Fatalf("current ledger refused: %v", err)
		}
	}
	if got := files.reads.Load(); got != afterStartup {
		t.Fatalf("verification reread the chain: %d reads after startup, want %d", got, afterStartup)
	}
	for _, m := range checker.chain {
		if m.sql != "" {
			t.Fatalf("checker retains migration %s SQL text", m.version)
		}
	}
}

func TestCheckerKeepsLedgerVerdicts(t *testing.T) {
	files := fstest.MapFS{
		"000001_a.sql":  {Data: []byte("SELECT 1;")},
		"000002_b.sql":  {Data: []byte("SELECT 2;")},
		schemaMinFile:   {Data: []byte("000002\n")},
		"not_sql.txt":   {Data: []byte("ignored")},
		"000003_c.sql~": {Data: []byte("ignored")},
	}
	checker, err := NewChecker(files)
	if err != nil {
		t.Fatal(err)
	}
	good := map[string]string{"000001": checksum("SELECT 1;"), "000002": checksum("SELECT 2;")}
	if err := checker.verify(good); err != nil {
		t.Fatalf("exact ledger refused: %v", err)
	}
	for name, recorded := range map[string]map[string]string{
		"modified": {"000001": "modified", "000002": checksum("SELECT 2;")},
		"missing":  {"000002": checksum("SELECT 2;")},
		"older":    {"000001": checksum("SELECT 1;")},
		"empty":    {},
	} {
		if err := checker.verify(recorded); err == nil {
			t.Fatalf("%s ledger accepted", name)
		}
	}
	if _, err := NewChecker(fstest.MapFS{"000001_a.sql": {Data: []byte("SELECT 1;")}}); err == nil {
		t.Fatal("checker without a schema minimum accepted")
	}
}

// TestCheckerPerCallCostDropped pins the readiness fix: the legacy check
// reloaded and hashed every embedded migration on each call, the prepared
// checker only compares the ledger with checksums computed at startup.
func TestCheckerPerCallCostDropped(t *testing.T) {
	recorded := fullLedger(t, dbmigrations.Files)
	checker, err := NewChecker(dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	legacy := testing.AllocsPerRun(5, func() {
		if err := legacyVerify(dbmigrations.Files, recorded); err != nil {
			t.Fatal(err)
		}
	})
	prepared := testing.AllocsPerRun(50, func() {
		if err := checker.verify(recorded); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("allocations per ledger verification: legacy %.0f, prepared %.0f", legacy, prepared)
	// Normally 0 against ~2,400; race instrumentation adds a few dozen.
	if prepared*10 > legacy {
		t.Fatalf("prepared verification allocates %.0f per call, legacy %.0f: want at least 10x fewer", prepared, legacy)
	}
}

// legacyVerify is the per-call work migrate.Check did before the checker.
func legacyVerify(files fs.FS, recorded map[string]string) error {
	chain, err := loadMigrations(files)
	if err != nil {
		return err
	}
	min, err := loadMinSupported(files)
	if err != nil {
		return err
	}
	return checkLedger(chain, min, recorded)
}

// BenchmarkLedgerVerification compares one readiness ledger verification
// before (reload and hash the embedded chain) and after (prepared checker).
func BenchmarkLedgerVerification(b *testing.B) {
	recorded := fullLedger(b, dbmigrations.Files)
	checker, err := NewChecker(dbmigrations.Files)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("legacy", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := legacyVerify(dbmigrations.Files, recorded); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("prepared", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := checker.verify(recorded); err != nil {
				b.Fatal(err)
			}
		}
	})
}
