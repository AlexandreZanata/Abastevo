//go:build integration

package migrate

import (
	"testing"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// The planner chooses the index of the public search by the names it keeps a
// sample of; the usual hundred made it look for a rare name in the whole table.
func TestThePublicSearchKeepsALargerSampleOfNames(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	if _, err := conn.Exec(ctx, `INSERT INTO directory_stations(id,display_name)
		SELECT gen_random_uuid(), 'Synthetic ' || md5(n::text) FROM generate_series(1,5000) n`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `ANALYZE directory_stations`); err != nil {
		t.Fatal(err)
	}
	var names int
	if err := conn.QueryRow(ctx, `SELECT cardinality(histogram_bounds::text::text[]) FROM pg_stats
		WHERE schemaname='public' AND tablename='directory_stations' AND attname='public_search_name'`).Scan(&names); err != nil || names != 301 {
		t.Fatalf("sample of %d names err=%v", names, err)
	}
}
