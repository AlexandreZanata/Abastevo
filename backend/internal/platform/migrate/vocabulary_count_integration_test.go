//go:build integration

package migrate

import (
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// The operator counts the rows that the new checks would refuse before the
// release that brings them, on the schema that is live. The answer must be the
// one of the checks themselves, or a release stops at a row that nobody saw.
func TestTheCountBeforeTheReleaseAgreesWithTheChecks(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	chain, _, _ := chainBefore(t, stationPlaceIntegrity)
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	write := func(statement string, values ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, statement, values...); err != nil {
			t.Fatal(statement, err)
		}
	}
	report, err := os.ReadFile("../../../../infra/db/vocabulary-count.sql")
	if err != nil {
		t.Fatal(err)
	}
	refused := func() map[string]int {
		t.Helper()
		rows, err := conn.Query(ctx, string(report))
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int{}
		var rule string
		var count int
		if _, err := pgx.ForEachRow(rows, []any{&rule, &count}, func() error { counts[rule] = count; return nil }); err != nil {
			t.Fatal(err)
		}
		return counts
	}

	write(`SET session_replication_role = replica`)
	for _, statement := range vocabularyWrites {
		for _, fuel := range []string{"ETHANOL", "ETHANOL_HYDRATED", "GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM_GRADE",
			"DIESEL_S500", "DIESEL_S10", "CNG", "LPG_P13", "ELECTRIC_DC", "ELECTRIC_AC", "GASOLINE", ""} {
			for _, unit := range []string{"L", "M3", "KG_13", "KWH", "LITRE", ""} {
				write(statement, fuel, unit)
			}
		}
	}
	for _, statement := range cityWrites {
		for _, city := range []string{"5107909", "510790", "51079090", "51079O9", ""} {
			write(statement, city)
		}
	}
	write(cityWrites["registry_assertions_municipality_code_check"], nil)
	write(`INSERT INTO directory_location_revisions(id, station_id, point, quality, provider, source_reference)
		VALUES ('00000000-0000-0000-0000-0000000000a1', gen_random_uuid(), 'SRID=4326;POINT(-55.5 -11.86)', 'reviewed', 'synthetic', 'test')`)
	write(`INSERT INTO directory_stations(id, display_name, state, municipality_code, current_revision_id) VALUES
		(gen_random_uuid(), 'Synthetic station', 'MT', '5107909', '00000000-0000-0000-0000-0000000000a1'),
		(gen_random_uuid(), 'Synthetic station', NULL, NULL, NULL),
		(gen_random_uuid(), 'Synthetic station', 'mt', '5107909', NULL),
		(gen_random_uuid(), 'Synthetic station', 'M1', '510790', NULL),
		(gen_random_uuid(), 'Synthetic station', '', '', gen_random_uuid())`)
	before := refused()

	want := map[string]int{"directory_stations_state_check": 3, "directory_stations_municipality_code_check": 2, "directory_stations_current_revision_fkey": 1}
	write(`DELETE FROM directory_stations`)
	chain, _, _ = chainBefore(t, "vocabulary_checks_validated.sql")
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, `SELECT conname::text, conrelid::regclass::text, pg_get_expr(conbin, conrelid) FROM pg_constraint
		WHERE NOT convalidated AND conname = ANY($1)`, slices.Concat(slices.Collect(maps.Keys(vocabularyWrites)), slices.Collect(maps.Keys(cityWrites))))
	if err != nil {
		t.Fatal(err)
	}
	type check struct{ Name, Table, Expression string }
	checks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[check])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		var count int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM `+c.Table+` WHERE NOT (`+c.Expression+`)`).Scan(&count); err != nil || count == 0 {
			t.Fatal(c.Name, count, err)
		}
		want[c.Name] = count
	}
	if len(checks) != len(vocabularyWrites)+len(cityWrites) || !maps.Equal(before, want) {
		t.Fatalf("the count says %v, the checks refuse %v", before, want)
	}

	// Without those rows every count is zero, and the whole release passes.
	for _, c := range checks {
		write(`DELETE FROM ` + c.Table + ` WHERE NOT (` + c.Expression + `)`)
	}
	for rule, count := range refused() {
		if count != 0 {
			t.Errorf("%s: %d", rule, count)
		}
	}
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
}
