//go:build integration

package adapters_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The 26 tables of migration 000259.
var managementTables = []string{"org_f6_commands", "org_fuel_tanks", "org_fuel_tank_movements", "org_fuel_tank_reconciliations", "org_internal_fuelings", "org_operating_cost_entries",
	"org_asset_document_links", "org_maintenance_plans", "org_maintenance_occurrences", "org_work_orders", "org_compliance_items", "org_fleet_components", "org_parts_stock_items",
	"org_insurance_policies", "org_kpi_snapshots", "org_price_comparisons", "org_finding_settings", "org_finding_runs", "org_findings", "org_report_schedules",
	"org_recurring_and_fine_costs", "org_payable_statements", "org_retention_and_holds", "org_consolidation_grants", "org_custom_roles", "org_voluntary_price_publications"}

// B-BR-EMP-591: every management table hides its rows from another company, has
// no foreign key to an asset, a unit or a cost centre, and refuses a record
// that names one of another company, in a new row and in a change.
func TestManagementTablesNameOnlyTheirOwnCompany(t *testing.T) {
	x := newManagementReferences(t)
	if len(managementTables) != 26 {
		t.Fatal("tables", len(managementTables))
	}
	checked, changed, old := 0, 0, 0
	for _, table := range managementTables {
		var facts string
		if err := x.admin.QueryRow(t.Context(), `SELECT concat_ws(' ',c.relrowsecurity,c.relforcerowsecurity,(SELECT count(*)>0 FROM pg_policy WHERE polrelid=c.oid),
 (SELECT count(*)>0 FROM pg_trigger WHERE tgrelid=c.oid AND NOT tgisinternal AND tgenabled='O' AND tgtype&7=7),
 (SELECT count(*) FROM pg_constraint WHERE conrelid=c.oid AND contype='f' AND confrelid IN('org_assets'::regclass,'org_units'::regclass,'org_cost_centres'::regclass)))
 FROM pg_class c WHERE c.oid=to_regclass('public.'||$1)`, table).Scan(&facts); err != nil || facts != "t t t t 0" {
			t.Error(table, "security, forced, policy, guard of each new row, foreign keys:", facts, err)
		}
		if table == "org_kpi_snapshots" {
			// Nothing writes it: the application cannot even read it.
			if x.may(t, table, "SELECT") || x.may(t, table, "INSERT") || x.may(t, table, "UPDATE") {
				t.Error("the application reaches", table)
			}
			continue
		}
		isolationRow(t, x.admin, x.mine, table)
		x.ofItsTank(t, table)
		for org, want := range map[string]string{x.mine: "true", x.other: "false"} {
			if got := x.visible(t, org, table); got != want {
				t.Error(table, "rows in sight of the company", got, "want", want)
			}
		}
		var columns []string
		if err := x.admin.QueryRow(t.Context(), `SELECT COALESCE(array_agg(column_name::text ORDER BY column_name),'{}') FROM information_schema.columns
 WHERE table_schema='public' AND table_name=$1 AND column_name IN('asset_id','unit_id','cost_centre_id','subject_id','asset_ids_json')`, table).Scan(&columns); err != nil {
			t.Fatal(table, err)
		}
		// The synthetic row names records that do not exist, as an old row may: a
		// change that leaves its references alone is not refused by the new guard.
		var guarded bool
		if err := x.admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass('public.'||$1) AND tgfoid='org_f6_reference_guard'::regproc)`, table).Scan(&guarded); err != nil {
			t.Fatal(table, err)
		}
		if guarded && x.may(t, table, "UPDATE") {
			old++
			if got := x.run(t, `UPDATE `+table+` SET org_id=org_id WHERE org_id=$1`); got == "private reference not found" {
				t.Error(table, "an old row cannot be changed any more")
			}
		}
		for _, column := range columns {
			for _, kind := range referenceKinds[column] {
				foreign, own := x.references(t, table, column, kind, x.otherID[kind]), x.references(t, table, column, kind, x.mineID[kind])
				checked++
				for n, statement := range []string{"new row", "change"} {
					if n == 1 && !x.may(t, table, "UPDATE") {
						continue
					}
					changed += n
					if foreign[n] != "private reference not found" {
						t.Error(table, column, kind, statement, "of another company:", foreign[n])
					}
					if own[n] == "private reference not found" {
						t.Error(table, column, kind, statement, "of the same company was refused")
					}
				}
			}
		}
	}
	if checked < 25 || changed < 8 || old < 5 {
		t.Error("references checked", checked, "in a change", changed, "old rows", old)
	}
}

var referenceKinds = map[string][]string{"asset_id": {"ASSET"}, "unit_id": {"UNIT"}, "cost_centre_id": {"COST_CENTRE"}, "subject_id": {"ASSET"}, "asset_ids_json": {"ASSET"}}

type managementReferences struct {
	admin, runtime  *pgxpool.Pool
	role            string
	mine, other     string
	mineID, otherID map[string]string
}

// newManagementReferences are two companies with one asset, one unit and one
// cost centre each.
func newManagementReferences(t *testing.T) managementReferences {
	t.Helper()
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	x := managementReferences{admin: fx.f.Admin, runtime: fx.f.Runtime, mine: fx.scope.OrgID().String(), other: onboardingID(t), mineID: map[string]string{}, otherID: map[string]string{}}
	if _, err := x.admin.Exec(t.Context(), `INSERT INTO organizations(org_id) VALUES($1)`, x.other); err != nil {
		t.Fatal(err)
	}
	// The grants of the script belong to the role that the pool really uses.
	if err := x.runtime.QueryRow(t.Context(), `SELECT current_user`).Scan(&x.role); err != nil {
		t.Fatal(err)
	}
	for org, ids := range map[string]map[string]string{x.mine: x.mineID, x.other: x.otherID} {
		for kind, table := range map[string]string{"ASSET": "org_assets", "UNIT": "org_units", "COST_CENTRE": "org_cost_centres"} {
			isolationRow(t, x.admin, org, table)
			var id string
			if err := x.admin.QueryRow(t.Context(), `SELECT min(id::text) FROM `+table+` WHERE org_id=$1`, org).Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids[kind] = id
		}
	}
	return x
}

// ofItsTank gives the synthetic row the synthetic tank: a movement and an
// internal fueling are checked against it first.
func (x managementReferences) ofItsTank(t *testing.T, table string) {
	t.Helper()
	if _, err := x.admin.Exec(t.Context(), `DO $$BEGIN
 IF EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='`+table+`' AND column_name='tank_id') THEN
  SET LOCAL session_replication_role='replica';
  UPDATE `+table+` SET tank_id=(SELECT k.id FROM org_fuel_tanks k LIMIT 1);
 END IF;
END $$`); err != nil {
		t.Fatal(table, err)
	}
}

// visible answers whether the serving role sees a row of x.mine from org.
func (x managementReferences) visible(t *testing.T, org, table string) string {
	t.Helper()
	tx, err := x.runtime.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
		t.Fatal(err)
	}
	var seen string
	if err := tx.QueryRow(t.Context(), `SELECT (count(*)>0)::text FROM `+table).Scan(&seen); err != nil {
		t.Fatal(table, err)
	}
	return seen
}

func (x managementReferences) may(t *testing.T, table, right string) bool {
	t.Helper()
	var may bool
	if err := x.admin.QueryRow(t.Context(), `SELECT has_table_privilege($1,$2,$3)`, x.role, table, right).Scan(&may); err != nil {
		t.Fatal(err)
	}
	return may
}

// references puts one identifier in a copy of the synthetic row and in the row
// itself, each in a transaction that does not stay, and answers the refusals.
func (x managementReferences) references(t *testing.T, table, column, kind, id string) [2]string {
	t.Helper()
	change := fmt.Sprintf(`jsonb_build_object('%s',%s)`, column, map[bool]string{true: `jsonb_build_array('` + id + `')`, false: `'` + id + `'`}[column == "asset_ids_json"])
	if column == "subject_id" {
		change += fmt.Sprintf(`||jsonb_build_object('subject_kind','%s')`, kind)
	}
	// The other references of the synthetic row name nothing at all.
	own := []string{}
	for other, kinds := range referenceKinds {
		if other != column && other != "asset_ids_json" && len(kinds) == 1 && other != "subject_id" {
			own = append(own, fmt.Sprintf(`'%s','%s'`, other, x.mineID[kinds[0]]))
		}
	}
	row := `to_jsonb(r)||jsonb_build_object(` + strings.Join(own, ",") + `)||` + change
	copied := x.run(t, fmt.Sprintf(`INSERT INTO %[1]s SELECT (jsonb_populate_record(NULL::%[1]s,%[2]s||jsonb_build_object('id',gen_random_uuid()))).* FROM %[1]s r WHERE r.org_id=$1`, table, row))
	var set string
	if err := x.admin.QueryRow(t.Context(), `SELECT string_agg(format('%1$I=c.%1$I',column_name),',') FROM information_schema.columns
 WHERE table_schema='public' AND table_name=$1 AND column_name IN('asset_id','unit_id','cost_centre_id','subject_id','subject_kind','asset_ids_json')`, table).Scan(&set); err != nil {
		t.Fatal(table, err)
	}
	changed := x.run(t, fmt.Sprintf(`UPDATE %[1]s q SET %[3]s FROM (SELECT (jsonb_populate_record(NULL::%[1]s,%[2]s)).* FROM %[1]s r) c WHERE q.org_id=$1 AND c.id=q.id`, table, row, set))
	return [2]string{copied, changed}
}

// run answers the message of the refusal, or nothing.
func (x managementReferences) run(t *testing.T, statement string) string {
	t.Helper()
	tx, err := x.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.mine); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), statement, x.mine)
	var refused *pgconn.PgError
	if errors.As(err, &refused) {
		if refused.Code == "42601" || refused.Code == "42703" || refused.Code == "42804" {
			t.Fatal(statement, err)
		}
		return refused.Message
	}
	return ""
}
