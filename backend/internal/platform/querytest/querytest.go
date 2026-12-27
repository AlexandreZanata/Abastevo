//go:build integration

// Package querytest shows a test which statements the code under test sends:
// how many, and how PostgreSQL would run each of them.
package querytest

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Statement is one query as the code sent it.
type Statement struct {
	Name string // of the sqlc query, or empty
	SQL  string
	Args []any
}

// Log keeps the statements of one pool.
type Log struct {
	mu         sync.Mutex
	statements []Statement
}

// Watch opens a pool like the given one whose statements go to the log.
func Watch(t *testing.T, pool *pgxpool.Pool) (*pgxpool.Pool, *Log) {
	t.Helper()
	log := &Log{}
	config := pool.Config()
	config.ConnConfig.Tracer = log
	watched, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal("watched pool")
	}
	t.Cleanup(watched.Close)
	return watched, log
}

func (l *Log) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	s := Statement{SQL: data.SQL, Args: data.Args}
	if rest, ok := strings.CutPrefix(data.SQL, "-- name: "); ok {
		s.Name, _, _ = strings.Cut(rest, " ")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.statements = append(l.statements, s)
	return ctx
}

func (l *Log) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Take returns the statements since the last call.
func (l *Log) Take() []Statement {
	l.mu.Lock()
	defer l.mu.Unlock()
	taken := l.statements
	l.statements = nil
	return taken
}

// Plan is the plan of the first statement with this name. It runs nothing.
func Plan(t *testing.T, pool *pgxpool.Pool, statements []Statement, name string) string {
	t.Helper()
	for _, s := range statements {
		if s.Name != name {
			continue
		}
		rows, err := pool.Query(t.Context(), "EXPLAIN (COSTS OFF) "+s.SQL, s.Args...)
		if err != nil {
			t.Fatalf("explain %s: %v", name, err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatalf("explain %s: %v", name, err)
		}
		return strings.Join(lines, "\n")
	}
	t.Fatalf("%s was not sent", name)
	return ""
}
