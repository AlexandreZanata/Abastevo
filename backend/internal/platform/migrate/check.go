package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrUnreachable means the database did not answer the check, so nothing is
// known about its schema and the caller may ask again. Every other error of
// Check is a verdict: retrying cannot change it.
var ErrUnreachable = errors.New("migrate: database unreachable")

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

// Database is the state of the server that answered a check.
type Database struct {
	// Recovering marks a standby: it serves reads and refuses every write.
	Recovering bool
	// Replayed is false on a standby that has applied no transaction since it
	// started, so that nothing tells how old its data are.
	Replayed bool
	// ReplayAge is the age of the last transaction that a standby applied.
	ReplayAge time.Duration
}

// Check verifies the schema ledger against the embedded chain and the declared
// compatibility floor without applying DDL. A newer additive schema is
// accepted within the expand/contract window; missing or modified known
// migrations remain incompatible. Only the explicit migrator may change the
// schema. Never disclose SQL/DSNs in the public readiness result.
func (c *Checker) Check(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := c.Inspect(ctx, pool)
	return err
}

// Inspect is Check that also reports the state of the server, read in the same
// round trip. The state is valid together with a verdict about the schema and
// empty when the server did not answer.
func (c *Checker) Inspect(ctx context.Context, pool *pgxpool.Pool) (Database, error) {
	server, recorded, err := readLedger(ctx, pool)
	if err != nil {
		return Database{}, err
	}
	return server, c.judge(server, recorded)
}

// judge adds the rule of a standby: it holds every migration that this program
// knows. A primary may be one release behind, since the release that needs the
// new part brings it; a standby only receives what the primary has replicated.
func (c *Checker) judge(server Database, recorded map[string]string) error {
	if err := c.verify(recorded); err != nil {
		return err
	}
	newest := c.chain[len(c.chain)-1].version
	if _, applied := recorded[newest]; server.Recovering && !applied {
		return fmt.Errorf("migrate: standby has not received migration %s", newest)
	}
	return nil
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

// serverState answers one row. A promoted server keeps the last replay time of
// its days as a standby, so the age counts only together with recovering.
const serverState = `SELECT pg_is_in_recovery() AS recovering,
	extract(epoch FROM clock_timestamp() - pg_last_xact_replay_timestamp())::float8 AS replay_age`

func database(recovering bool, age *float64) Database {
	if !recovering || age == nil {
		return Database{Recovering: recovering}
	}
	// The two servers have their own clocks: an age is never negative.
	return Database{Recovering: true, Replayed: true, ReplayAge: time.Duration(max(*age, 0) * float64(time.Second))}
}

// ReadDatabase reports the state of the server without its schema.
func ReadDatabase(ctx context.Context, pool *pgxpool.Pool) (Database, error) {
	var recovering bool
	var age *float64
	if err := pool.QueryRow(ctx, serverState).Scan(&recovering, &age); err != nil {
		return Database{}, ErrUnreachable
	}
	return database(recovering, age), nil
}

// readLedger joins the state of the server to the ledger. The left join answers
// one row for an empty ledger too.
func readLedger(ctx context.Context, pool *pgxpool.Pool) (Database, map[string]string, error) {
	rows, err := pool.Query(ctx, `SELECT server.recovering, server.replay_age, ledger.version, ledger.checksum
		FROM (`+serverState+`) AS server
		LEFT JOIN schema_migrations AS ledger ON true`)
	if err != nil {
		if unreachable(err) {
			return Database{}, nil, ErrUnreachable
		}
		return Database{}, nil, fmt.Errorf("migrate: schema unavailable")
	}
	defer rows.Close()
	var server Database
	recorded := map[string]string{}
	for rows.Next() {
		var recovering bool
		var age *float64
		var version, sum *string
		if err := rows.Scan(&recovering, &age, &version, &sum); err != nil {
			return Database{}, nil, fmt.Errorf("migrate: invalid ledger")
		}
		server = database(recovering, age)
		if version != nil && sum != nil {
			recorded[*version] = *sum
		}
	}
	if err := rows.Err(); err != nil {
		if unreachable(err) {
			return Database{}, nil, ErrUnreachable
		}
		return Database{}, nil, fmt.Errorf("migrate: ledger unavailable")
	}
	return server, recorded, nil
}

// unreachable separates a server that did not answer, or answered that it is
// starting, stopping or full, from one that answered about the schema.
func unreachable(err error) bool {
	var answer *pgconn.PgError
	if !errors.As(err, &answer) {
		return true
	}
	return strings.HasPrefix(answer.Code, "08") || // connection exception
		strings.HasPrefix(answer.Code, "53") || // insufficient resources
		strings.HasPrefix(answer.Code, "57P") // shutdown, crash, cannot connect now
}
