package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// RefreshStatistics analyzes the tables of this role that hold rows and have a
// column without statistics, and names them. A migration that rewrites a column
// discards what the planner knew about it, and autovacuum counts only written
// rows, so it does not come back for that: until then every search on the
// column is planned blind.
//
// It never waits long for a table and goes on to the next one, so the error
// names what is left and gives no reason to stop a release.
func RefreshStatistics(ctx context.Context, dsn string) ([]string, error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("migrate: statistics connect: %w", err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "SET lock_timeout = '3s'; SET statement_timeout = '30s'"); err != nil {
		return nil, fmt.Errorf("migrate: statistics limits: %w", err)
	}
	// Below a thousand rows any plan is fast. A rewritten table without an index
	// loses its row count too (-1): its size answers then.
	rows, err := conn.Query(ctx, `
		SELECT c.relname::text FROM pg_class c
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'm')
			AND (c.reltuples >= 1000 OR c.reltuples < 0 AND pg_relation_size(c.oid) > 65536)
			AND pg_has_role(c.relowner, 'USAGE')
			AND EXISTS (
				SELECT FROM pg_attribute a
				WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped AND a.attgenerated <> 'v'
					AND a.attstattarget IS DISTINCT FROM 0
					AND NOT EXISTS (SELECT FROM pg_stats s
						WHERE s.schemaname = 'public' AND s.tablename = c.relname AND s.attname = a.attname))
		ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("migrate: statistics state: %w", err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("migrate: statistics state: %w", err)
	}
	var analyzed []string
	var left []error
	for _, table := range tables {
		if _, err := conn.Exec(ctx, "ANALYZE "+pgx.Identifier{"public", table}.Sanitize()); err != nil {
			left = append(left, fmt.Errorf("migrate: statistics of %s: %w", table, err))
			continue
		}
		analyzed = append(analyzed, table)
	}
	return analyzed, errors.Join(left...)
}
