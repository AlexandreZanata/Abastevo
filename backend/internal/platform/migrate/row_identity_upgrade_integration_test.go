//go:build integration

package migrate

import (
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// Every table names its rows. The three that did not get a number, stored rows
// included, and the statements of the running release go on as they are.
func TestEveryTableHasAPrimaryKey(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	chain, name, sql := chainBefore(t, "row_identity.sql")
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	without := func() []string {
		var tables []string
		if err := conn.QueryRow(ctx, `SELECT coalesce(array_agg(c.relname::text ORDER BY c.relname), '{}') FROM pg_class AS c
			WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
				AND NOT EXISTS (SELECT FROM pg_constraint AS k WHERE k.conrelid = c.oid AND k.contype = 'p')`).Scan(&tables); err != nil {
			t.Fatal(err)
		}
		return tables
	}
	numbered := map[string]int{"contributor_github_links": 3, "contributor_profile_edits": 3, "org_checklist_template_targets": 6}
	if tables := without(); len(tables) != len(numbered) {
		t.Fatalf("tables without a primary key before the migration: %v", tables)
	}
	// The statements of the running release, on both sides of the migration. The
	// guards of other rules stay out of the way.
	const account = "00000000-0000-4000-8000-0000000000a1"
	if _, err := conn.Exec(ctx, `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	write := func() {
		t.Helper()
		for _, statement := range []string{
			`UPDATE contributor_github_links SET revoked_at = now() WHERE account_id = '` + account + `' AND revoked_at IS NULL`,
			`INSERT INTO contributor_github_links (account_id, github_login, linked_at) VALUES ('` + account + `', 'synthetic', '2026-12-30T12:00:00Z')`,
			`INSERT INTO contributor_profile_edits (account_id, edited_at) VALUES ('` + account + `', '2026-12-30T12:00:00Z')`,
			`INSERT INTO org_checklist_template_targets (org_id, template_id, version, category_id, asset_id)
				SELECT '` + account + `', gen_random_uuid(), 1, CASE WHEN n = 1 THEN gen_random_uuid() END, CASE WHEN n = 2 THEN gen_random_uuid() END FROM generate_series(1, 2) AS n`,
		} {
			if _, err := conn.Exec(ctx, statement); err != nil {
				t.Fatalf("%s: %v", statement, err)
			}
		}
	}
	write()
	write()
	chain[name] = &fstest.MapFile{Data: sql}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	write()
	for table, want := range numbered {
		var rows, ids int
		if err := conn.QueryRow(ctx, `SELECT count(*), count(DISTINCT id) FROM `+table).Scan(&rows, &ids); err != nil || rows != want || ids != want {
			t.Fatalf("%s: %d rows with %d numbers, want %d, err=%v", table, rows, ids, want, err)
		}
	}
	// The whole chain, so a later table is held to it too.
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	if tables := without(); len(tables) != 0 {
		t.Fatalf("tables without a primary key: %v", tables)
	}
}
