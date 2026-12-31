//go:build integration

package migrate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// vocabularyWrites holds one insert for each table: $1 is the fuel, $2 the unit.
var vocabularyWrites = map[string]string{
	"community_observations_fuel_unit_check": `INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,
		amount_milli_brl,raw_price_text,condition_kind,qualifier_key,received_at,policy_version)
		VALUES(gen_random_uuid(),'synthetic',gen_random_uuid()::text,gen_random_uuid(),$1,$2,5990,'5,99','STANDARD','STANDARD',now(),'test')`,
	"community_current_prices_fuel_unit_check": `INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,
		amount_milli_brl,availability,algorithm_version,policy_config_version)
		VALUES(gen_random_uuid(),$1,$2,'STANDARD','STANDARD',5990,'AVAILABLE','test','test')`,
	"official_city_weeks_fuel_unit_check": `INSERT INTO official_city_weeks(revision_id,municipality_code,fuel_product,unit,station_count,
		observation_count,sum_milli_brl,min_milli_brl,max_milli_brl) VALUES(gen_random_uuid(),'5107909',$1,$2,1,1,5990,5990,5990)`,
	"official_price_comparisons_fuel_unit_check": `INSERT INTO official_price_comparisons(station_id,fuel_product,unit,revision_id,municipality_code,
		last_amount_milli_brl,last_survey_start,weeks_4,weeks_12,weeks_52)
		VALUES(gen_random_uuid(),$1,$2,gen_random_uuid(),'5107909',5990,'2026-12-20',0,0,0)`,
	"map_assertion_prices_fuel_unit_check": `INSERT INTO map_assertion_prices(generation_id,assertion_id,station_id,source,product,unit,amount_milli_brl,observed_at)
		VALUES(gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),'ANP',$1,$2,5990,'2026-12-20')`,
	"org_fuel_redemptions_fuel_unit_check": `INSERT INTO org_fuel_redemptions(org_id,id,authorization_id,agreement_id,station_id,employee_id,
		fuel_product,unit,quantity_milli,price_milli_brl,total_centavos,operation_id,confirmed_by_account_id)
		VALUES(gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),$1,$2,10000,5990,5990,gen_random_uuid(),gen_random_uuid())`,
	"org_internal_fuelings_fuel_unit_check": `INSERT INTO org_internal_fuelings(org_id,id,operation_id,tank_id,movement_id,asset_id,product,unit,
		quantity_milli,cost_centavos,fill,occurred_at,reporting_day,author_membership_id)
		VALUES(gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),$1,$2,10000,5990,'FULL',now(),'2026-12-20',gen_random_uuid())`,
}

var cityWrites = map[string]string{
	"official_price_comparisons_municipality_code_check": strings.Replace(strings.Replace(vocabularyWrites["official_price_comparisons_fuel_unit_check"],
		"$1,$2", "'CNG','M3'", 1), "'5107909'", "$1", 1),
	"registry_assertions_municipality_code_check": `INSERT INTO registry_assertions(id,run_id,source,source_key,checksum,display_name,municipality_code)
		VALUES(gen_random_uuid(),gen_random_uuid(),'registry-csv','synthetic',gen_random_uuid()::text,'Synthetic station',$1)`,
}

// The database keeps the fuels, units and city codes that the code writes. The
// checks come in two steps: the first refuses new rows only, so it reads nothing
// and holds its tables for an instant; the second reads the stored rows while
// others read and write them, and stops the release at a row that breaks a check.
func TestStoredFuelUnitAndCityAreChecked(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	chain, _, _ := chainBefore(t, "community_price_vocabulary.sql")
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	// Foreign keys and guards of other rules stay out of the way; checks do not.
	if _, err := conn.Exec(ctx, `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	write := func(statement string, values ...any) error {
		_, err := conn.Exec(ctx, statement, values...)
		return err
	}
	for name, statement := range vocabularyWrites {
		if err := write(statement, "GASOLINE_REGULAR", "KWH"); err != nil {
			t.Fatalf("%s before the check: %v", name, err)
		}
	}
	for name, statement := range cityWrites {
		if err := write(statement, "510790"); err != nil {
			t.Fatalf("%s before the check: %v", name, err)
		}
	}

	var names []string
	for _, writes := range []map[string]string{vocabularyWrites, cityWrites} {
		for name := range writes {
			names = append(names, name)
		}
	}
	validated := func() (added, whole int) {
		if err := conn.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE convalidated) FROM pg_constraint WHERE conname = ANY($1)`, names).
			Scan(&added, &whole); err != nil {
			t.Fatal(err)
		}
		return added, whole
	}
	step := func(label string) error {
		_, name, sql := chainBefore(t, label)
		chain[name] = &fstest.MapFile{Data: sql}
		_, err := Apply(ctx, dsn, chain)
		return err
	}
	for _, label := range []string{"community_price_vocabulary.sql", "derived_price_vocabulary.sql", "registry_city_code.sql"} {
		if err := step(label); err != nil {
			t.Fatalf("a stored row stopped %s: %v", label, err)
		}
	}
	if added, whole := validated(); added != len(names) || whole != 0 {
		t.Fatalf("%d of %d checks, %d read the stored rows", added, len(names), whole)
	}

	// Each fuel has one unit in every table; the map package has its own name for ethanol.
	fuels := []kernel.Product{kernel.Ethanol, kernel.GasolineRegular, kernel.GasolineAdditived, kernel.GasolinePremiumGrade,
		kernel.DieselS500, kernel.DieselS10, kernel.CNG, kernel.LPGP13, "ETHANOL_HYDRATED", "ELECTRIC_DC", "ELECTRIC_AC"}
	units := []string{"L", "M3", "KG_13", "KWH"}
	electric := []kernel.Product{"ELECTRIC_DC", "ELECTRIC_AC"}
	for name, statement := range vocabularyWrites {
		for _, fuel := range fuels {
			unit := "KWH"
			known := !slices.Contains(electric, fuel)
			if u, err := fuel.Unit(); err == nil {
				unit = string(u)
			}
			switch name {
			case "map_assertion_prices_fuel_unit_check":
				known = known && fuel != kernel.Ethanol
				if fuel == "ETHANOL_HYDRATED" {
					unit = "L"
				}
			case "org_internal_fuelings_fuel_unit_check": // The fuels of a company tank.
				known = fuel != "ETHANOL_HYDRATED" && fuel != kernel.LPGP13
			case "org_fuel_redemptions_fuel_unit_check": // The fuels of an agreement.
				known = known && fuel != "ETHANOL_HYDRATED" && fuel != kernel.GasolinePremiumGrade
			default:
				known = known && fuel != "ETHANOL_HYDRATED"
			}
			for _, other := range units {
				stored := known && other == unit
				if name == "org_fuel_redemptions_fuel_unit_check" {
					stored = known && other != "KWH" // An agreement does not tie the unit to the fuel.
				}
				err := write(statement, string(fuel), other)
				if want := stored; want && err != nil || !want && !violates(err, name) {
					t.Errorf("%s: %s in %s: %v, want stored=%v", name, fuel, other, err, want)
				}
			}
		}
	}
	for name, statement := range cityWrites {
		for city, want := range map[string]bool{"5107909": true, "": false, "510790": false, "51079090": false, "51079O9": false, "５１０７９０９": false} {
			if err := write(statement, city); want && err != nil || !want && !violates(err, name) {
				t.Errorf("%s: %q: %v, want stored=%v", name, city, err, want)
			}
		}
	}
	// A row of the API discovery has no city.
	if err := write(cityWrites["registry_assertions_municipality_code_check"], nil); err != nil {
		t.Errorf("a registry row without a city: %v", err)
	}

	for left := len(names); left > 0; left-- {
		err := step("vocabulary_checks_validated.sql")
		name := violatedCheck(err)
		if !slices.Contains(names, name) {
			t.Fatalf("a stored row that breaks a check passed: %v", err)
		}
		if _, whole := validated(); whole != 0 {
			t.Fatalf("%d checks validated by a step that failed", whole)
		}
		removeRowsThatBreak(t, ctx, conn, name)
	}
	if err := step("vocabulary_checks_validated.sql"); err != nil {
		t.Fatal(err)
	}
	if added, whole := validated(); added != len(names) || whole != len(names) {
		t.Fatalf("%d checks, %d read the stored rows, want %d", added, whole, len(names))
	}
	if again, err := Apply(ctx, dsn, chain); err != nil || len(again) != 0 {
		t.Fatalf("replay %v err=%v", again, err)
	}
}

func violatedCheck(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23514" {
		return pg.ConstraintName
	}
	return ""
}

func removeRowsThatBreak(t *testing.T, ctx context.Context, conn *pgx.Conn, constraint string) {
	t.Helper()
	var table, expression string
	if err := conn.QueryRow(ctx, `SELECT conrelid::regclass::text, pg_get_expr(conbin, conrelid) FROM pg_constraint WHERE conname = $1`, constraint).
		Scan(&table, &expression); err != nil {
		t.Fatal(err)
	}
	if tag, err := conn.Exec(ctx, `DELETE FROM `+table+` WHERE NOT (`+expression+`)`); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("%s: removed %d rows, err=%v", constraint, tag.RowsAffected(), err)
	}
}
