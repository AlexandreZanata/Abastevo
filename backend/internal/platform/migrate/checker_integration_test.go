//go:build integration

package migrate

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// TestPreparedCheckerFollowsTheLedgerOnRealSQL proves the startup-prepared
// checker still observes every ledger change: it reads schema_migrations on
// each call and only the embedded expectation is computed once.
func TestPreparedCheckerFollowsTheLedgerOnRealSQL(t *testing.T) {
	ctx := context.Background()
	dsn := freshDB(t, testDSN(t))
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	checker, err := NewChecker(dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if err := checker.Check(ctx, pool); err == nil {
		t.Fatal("unmigrated database marked ready")
	}
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	if err := checker.Check(ctx, pool); err != nil {
		t.Fatalf("migrated database refused: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE schema_migrations SET checksum='modified' WHERE version='000001'"); err != nil {
		t.Fatal(err)
	}
	if err := checker.Check(ctx, pool); err == nil {
		t.Fatal("modified ledger marked ready by the prepared checker")
	}
	pool.Close()
	if err := checker.Check(ctx, pool); err == nil {
		t.Fatal("closed pool marked ready")
	}
}

// BenchmarkSchemaCheckOnRealSQL measures one readiness schema check against
// a migrated PostGIS database before (one-shot Check) and after (prepared
// Checker). Run: go test -tags integration -run '^$' -bench SchemaCheck.
func BenchmarkSchemaCheckOnRealSQL(b *testing.B) {
	ctx := context.Background()
	dsn := freshDB(b, testDSN(b))
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		b.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer pool.Close()
	checker, err := NewChecker(dbmigrations.Files)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("legacy", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := Check(ctx, pool, dbmigrations.Files); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("prepared", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := checker.Check(ctx, pool); err != nil {
				b.Fatal(err)
			}
		}
	})
}
