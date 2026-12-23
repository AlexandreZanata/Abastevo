package database

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Querier is what the generated queries need: a pool or a transaction.
type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// PerValue plans a read for its actual arguments. The plan that a prepared
// statement keeps does not know them, and an optional filter or a period needs
// another plan for Brazil than for one city.
type PerValue struct{ Querier }

func (p PerValue) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return p.Querier.Query(ctx, sql, append([]any{pgx.QueryExecModeCacheDescribe}, args...)...)
}

func (p PerValue) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return p.Querier.QueryRow(ctx, sql, append([]any{pgx.QueryExecModeCacheDescribe}, args...)...)
}
