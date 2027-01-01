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
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Options bounds pool resources. Tune only with measured pressure (P08).
type Options struct {
	MaxConns int32
	MinConns int32
	// MaxConnLifetime ends a connection, up to a sixth later at random:
	// connections that a burst opened together must not all be opened again
	// together, because each one costs the database tens of milliseconds.
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	ConnectTimeout    time.Duration
	HealthCheckPeriod time.Duration
	// StatementTimeout and IdleInTransactionTimeout are server-side ceilings
	// on every session of the pool. Zero keeps the server default; long
	// batch work (worker, operator commands) leaves them unset.
	StatementTimeout         time.Duration
	IdleInTransactionTimeout time.Duration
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
	opts.MaxConns, opts.MinConns = 18, 2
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

// CounterOptions suits a database that receives a few counters a minute from
// a process whose own database is another one: one connection, opened when
// there is something to write.
func CounterOptions() Options {
	opts := RequestOptions()
	opts.MaxConns, opts.MinConns = 1, 0
	return opts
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
		// The parser quotes the address, the login and the database name.
		return nil, errors.New("database: invalid dsn")
	}
	cfg.MaxConns = opts.MaxConns
	cfg.MinConns = opts.MinConns
	cfg.MaxConnLifetime = opts.MaxConnLifetime
	cfg.MaxConnLifetimeJitter = opts.MaxConnLifetime / 6
	cfg.MaxConnIdleTime = opts.MaxConnIdleTime
	cfg.HealthCheckPeriod = opts.HealthCheckPeriod
	cfg.ShouldPing = checkConnection
	cfg.ConnConfig.Tracer = requestTracer{}
	gate := newRecovery()
	cfg.BeforeConnect = gate.before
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
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: open pool: %w", err)
	}
	recoveries.Store(pool, gate)
	return &Pool{pool: pool}, nil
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
	recoveries.Delete(p.pool)
}
