package migrate

import (
	"context"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Checker verifies the schema ledger against an embedded chain whose
// versions and checksums were computed once. Readiness probes call Check
// repeatedly; rereading and hashing every embedded migration per call made
// an unauthenticated probe a CPU amplifier.
type Checker struct {
	chain []migration // version and checksum only; SQL text is dropped
	min   string
}

// NewChecker reads and hashes the embedded chain and its compatibility floor
// once. A malformed bundle fails here, at startup, not on a later probe.
func NewChecker(files fs.FS) (*Checker, error) {
	chain, err := loadMigrations(files)
	if err != nil {
		return nil, err
	}
	min, err := loadMinSupported(files)
	if err != nil {
		return nil, err
	}
	for i := range chain {
		chain[i].sql = ""
	}
	return &Checker{chain: chain, min: min}, nil
}

// Check verifies the schema ledger against the embedded chain and the declared
// compatibility floor without applying DDL. A newer additive schema is
// accepted within the expand/contract window; missing or modified known
// migrations remain incompatible. Only the explicit migrator may change the
// schema. Never disclose SQL/DSNs in the public readiness result.
func (c *Checker) Check(ctx context.Context, pool *pgxpool.Pool) error {
	recorded, err := readLedger(ctx, pool)
	if err != nil {
		return err
	}
	return c.verify(recorded)
}

func (c *Checker) verify(recorded map[string]string) error {
	return checkLedger(c.chain, c.min, recorded)
}

// Check is the one-shot form of Checker.Check for startup gates and tests.
// Long-lived callers build a Checker once instead.
func Check(ctx context.Context, pool *pgxpool.Pool, files fs.FS) error {
	checker, err := NewChecker(files)
	if err != nil {
		return err
	}
	return checker.Check(ctx, pool)
}

func readLedger(ctx context.Context, pool *pgxpool.Pool) (map[string]string, error) {
	rows, err := pool.Query(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: schema unavailable")
	}
	defer rows.Close()
	recorded := map[string]string{}
	for rows.Next() {
		var version, sum string
		if err := rows.Scan(&version, &sum); err != nil {
			return nil, fmt.Errorf("migrate: invalid ledger")
		}
		recorded[version] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: ledger unavailable")
	}
	return recorded, nil
}
