//go:build integration

package migrate

import (
	"testing"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

func upToDate(t *testing.T) *pgx.Conn {
	t.Helper()
	dsn := freshDB(t, testDSN(t))
	if _, err := Apply(t.Context(), dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	return session(t, dsn)
}

// A share of the table as the trigger moves away as the table grows: the week
// that everybody reads would stay without statistics. Each table must be
// tended after one of its usual writes, however many rows it has by then.
func TestUsualWritesReachAutovacuum(t *testing.T) {
	conn := upToDate(t)
	for _, c := range []struct {
		table, trigger string
		rows, writes   float64
	}{
		{"official_station_prices", "autovacuum_analyze", 5_000_000, 19_000},       // one weekly import
		{"official_station_prices", "autovacuum_vacuum_insert", 5_000_000, 19_000}, // one weekly import
		{"directory_stations", "autovacuum_vacuum", 50_000, 1_000},                 // less than one registry sync leaves dead
		{"job_queue", "autovacuum_analyze", 90_000, 1_500},                         // a small burst: each claim reads all of it until then
		{"job_queue", "autovacuum_vacuum", 90_000, 3_000},                          // the same burst, claimed and finished
		{"registry_assertions", "autovacuum_vacuum", 850_000, 32_000},              // one edition of the registry
	} {
		var needed float64
		if err := conn.QueryRow(t.Context(), `
			SELECT COALESCE((SELECT option_value FROM pg_class, pg_options_to_table(reloptions) WHERE oid = $1::text::regclass AND option_name = $2 || '_threshold'), current_setting($2 || '_threshold'))::float8
				+ $3 * COALESCE((SELECT option_value FROM pg_class, pg_options_to_table(reloptions) WHERE oid = $1::text::regclass AND option_name = $2 || '_scale_factor'), current_setting($2 || '_scale_factor'))::float8`,
			c.table, c.trigger, c.rows).Scan(&needed); err != nil {
			t.Fatal(err)
		}
		if needed > c.writes {
			t.Errorf("%s of %s waits for %.0f rows, want at most %.0f", c.trigger, c.table, needed, c.writes)
		}
	}
}

// Every membership is written into each index of the table, 45 000 a run.
func TestRunMembershipHasNoRepeatedIndex(t *testing.T) {
	conn := upToDate(t)
	rows, err := conn.Query(t.Context(), `
		SELECT narrow.indexrelid::regclass::text FROM pg_index AS narrow JOIN pg_index AS wide
			ON wide.indrelid = narrow.indrelid AND wide.indexrelid <> narrow.indexrelid
			AND wide.indkey::text LIKE narrow.indkey::text || ' %'
		WHERE narrow.indrelid = 'registry_run_assertions'::regclass AND NOT narrow.indisunique`)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(repeated) != 0 {
		t.Fatalf("%v only repeat the first columns of another index, %v", repeated, err)
	}
	var byAssertion bool
	if err := conn.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_index WHERE indexrelid = 'registry_membership_assertion_idx'::regclass AND indisvalid)`).Scan(&byAssertion); err != nil || !byAssertion {
		t.Fatalf("no index finds the runs of an assertion: %v", err)
	}
}
