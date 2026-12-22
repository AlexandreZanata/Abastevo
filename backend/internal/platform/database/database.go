// Package database owns the pgx pool lifecycle and its limits.
//
// Open is lazy: it validates options and the DSN shape without dialing, so a
// process can boot (live, not ready) while PostgreSQL is down. Ping surfaces
// dependency state for readiness checks. Generated per-module query packages
// run against Underlying; no module imports another module's generated
// package. Close on shutdown; a closed pool fails operations loudly.
package database

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Options bounds pool resources. Tune only with measured pressure (P08).
type Options struct {
	MaxConns int32
	MinConns int32
	// MinIdleConns are opened ahead of need, so that a reader rarely waits
	// for a new connection.
	MinIdleConns      int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	ConnectTimeout    time.Duration
	HealthCheckPeriod time.Duration
	// StatementTimeout and IdleInTransactionTimeout are server-side ceilings
	// on every session of the pool. Zero keeps the server default; long
	// batch work (worker, operator commands) leaves them unset.
	StatementTimeout         time.Duration
	IdleInTransactionTimeout time.Duration
	// WarmUp is a statement that every new session runs before its first
	// use, to load what the first reader would otherwise wait for. It is
	// bounded, and a session works the same when it fails.
	WarmUp string
}

// DefaultOptions is the single-host starting point: small, bounded, fast to
// fail when the database is unreachable.
func DefaultOptions() Options {
	return Options{
		MaxConns:          10,
		MinConns:          1,
		MaxConnLifetime:   30 * time.Minute,
		MaxConnIdleTime:   5 * time.Minute,
		ConnectTimeout:    5 * time.Second,
		HealthCheckPeriod: time.Minute,
	}
}

// RequestOptions suits a request-serving process. The transport drops a
// response after 15 seconds, so a statement that outlives it only holds a
// connection other readers need. The API divides these connections among its
// readers (readRooms in cmd/api), and two of them stay free for signed requests.
func RequestOptions() Options {
	opts := DefaultOptions()
	opts.MaxConns = 12
	opts.StatementTimeout = 15 * time.Second
	opts.IdleInTransactionTimeout = 30 * time.Second
	return opts
}

// ProbeOptions suits health checks, which must measure the database and not
// the queue of a busy request pool: two connections of their own, one always
// open, that give up before the readiness probe does.
func ProbeOptions() Options {
	opts := RequestOptions()
	opts.MaxConns, opts.MinConns = 2, 1
	opts.ConnectTimeout = time.Second
	opts.StatementTimeout = 2 * time.Second
	return opts
}

// warmGeography runs the operators of the nearby search once. The first one of
// a session loads PostGIS and its projection data, 40 to 90 ms on the server.
const warmGeography = `SELECT ST_AsText(p.a), ST_Distance(p.a, p.b), ST_DWithin(p.a, p.b, 100), p.a <-> p.b
FROM (SELECT ST_SetSRID(ST_MakePoint(x, 0), 4326)::geography AS a, ST_SetSRID(ST_MakePoint(0, x), 4326)::geography AS b
	FROM generate_series(1, 1) AS x) AS p`

// WithGeography prepares sessions for readers who ask for distances, and keeps
// two of them ready: opening one takes longer than most reads.
func (o Options) WithGeography() Options {
	o.WarmUp = warmGeography
	o.MinConns, o.MinIdleConns = max(o.MinConns, 2), max(o.MinIdleConns, 2)
	return o
}

// Pool wraps the pgx pool with validated limits.
type Pool struct {
	pool *pgxpool.Pool
}

// Open validates options and DSN shape, then creates the pool without
// dialing. A malformed DSN fails here; an unreachable database fails at Ping.
func Open(ctx context.Context, dsn string, opts Options) (*Pool, error) {
	if opts.MaxConns <= 0 {
		return nil, fmt.Errorf("database: max conns must be positive")
	}
	if opts.MinConns < 0 || opts.MinConns > opts.MaxConns {
		return nil, fmt.Errorf("database: min conns must be within [0, max conns]")
	}
	if opts.MinIdleConns < 0 || opts.MinIdleConns > opts.MaxConns {
		return nil, fmt.Errorf("database: min idle conns must be within [0, max conns]")
	}
	if opts.ConnectTimeout <= 0 {
		return nil, fmt.Errorf("database: connect timeout must be positive")
	}
	if opts.MaxConnLifetime < 0 || opts.MaxConnIdleTime < 0 {
		return nil, fmt.Errorf("database: lifetimes must not be negative")
	}
	if opts.HealthCheckPeriod <= 0 {
		return nil, fmt.Errorf("database: healthcheck period must be positive")
	}
	if opts.StatementTimeout < 0 || opts.IdleInTransactionTimeout < 0 {
		return nil, fmt.Errorf("database: session timeouts must not be negative")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("database: parse dsn: %w", err)
	}
	cfg.MaxConns = opts.MaxConns
	cfg.MinConns = opts.MinConns
	cfg.MinIdleConns = opts.MinIdleConns
	cfg.MaxConnLifetime = opts.MaxConnLifetime
	cfg.MaxConnIdleTime = opts.MaxConnIdleTime
	cfg.HealthCheckPeriod = opts.HealthCheckPeriod
	cfg.ConnConfig.ConnectTimeout = opts.ConnectTimeout
	for name, limit := range map[string]time.Duration{
		"statement_timeout":                   opts.StatementTimeout,
		"idle_in_transaction_session_timeout": opts.IdleInTransactionTimeout,
	} {
		if limit > 0 {
			cfg.ConnConfig.RuntimeParams[name] = strconv.FormatInt(limit.Milliseconds(), 10)
		}
	}
	for name, value := range plannerSettings {
		if _, chosen := cfg.ConnConfig.RuntimeParams[name]; !chosen {
			cfg.ConnConfig.RuntimeParams[name] = value
		}
	}
	if opts.WarmUp != "" {
		cfg.AfterConnect = warmUp(opts.WarmUp)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: open pool: %w", err)
	}
	return &Pool{pool: pool}, nil
}

// The server ends a slow warm-up and the session stays usable; the client limit
// is for a server that stopped answering, and costs the connection.
const (
	warmUpServerLimit = time.Second
	warmUpClientLimit = 3 * time.Second
)

// warmUp runs statement on a new connection. Only a connection that broke on
// the way is refused: a failed statement leaves a cold but working session.
func warmUp(statement string) func(context.Context, *pgx.Conn) error {
	// One message is one transaction, so the limit ends with the statement.
	bounded := fmt.Sprintf("SET LOCAL statement_timeout = %d; %s", warmUpServerLimit.Milliseconds(), statement)
	return func(ctx context.Context, conn *pgx.Conn) error {
		ctx, cancel := context.WithTimeout(ctx, warmUpClientLimit)
		defer cancel()
		if _, err := conn.PgConn().Exec(ctx, bounded).ReadAll(); err != nil && conn.IsClosed() {
			return fmt.Errorf("database: connection lost while it was prepared: %w", err)
		}
		return nil
	}
}

// plannerSettings match the servers this runs on: SSD storage with the data
// in memory. The server defaults price a random read as on a spinning disk,
// which made the planner sort whole cities, and compile short queries. A DSN
// that names one of them keeps its own value.
var plannerSettings = map[string]string{"random_page_cost": "1.1", "jit": "off"}

// Ping reports dependency state for readiness.
func (p *Pool) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}

// Underlying exposes the pool for generated queries and module adapters.
func (p *Pool) Underlying() *pgxpool.Pool {
	return p.pool
}

// Close drains the pool. Operations after Close fail; call once at shutdown.
func (p *Pool) Close() {
	p.pool.Close()
}
