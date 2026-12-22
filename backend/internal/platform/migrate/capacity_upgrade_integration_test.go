//go:build integration

package migrate

import (
	"context"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// pg_restore loads every table with an empty search_path. A function behind a
// constraint, index or generated column that names another object without its
// schema fails there and its table restores empty.
func TestEverySQLFunctionResolvesWithoutASearchPath(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `
		SELECT p.oid::regprocedure::text, pg_get_functiondef(p.oid)
		FROM pg_proc p JOIN pg_language l ON l.oid = p.prolang
		WHERE p.pronamespace = 'public'::regnamespace AND l.lanname = 'sql' AND p.prokind = 'f'
		  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')`)
	if err != nil {
		t.Fatal(err)
	}
	type function struct{ Name, Definition string }
	functions, err := pgx.CollectRows(rows, pgx.RowToStructByPos[function])
	if err != nil || len(functions) == 0 {
		t.Fatalf("functions=%d err=%v", len(functions), err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL search_path = ''`); err != nil {
		t.Fatal(err)
	}
	for _, f := range functions {
		// Redefining a function validates its body under the current path.
		err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
			_, err := sp.Exec(ctx, f.Definition)
			return err
		})
		if err != nil {
			t.Errorf("%s cannot be restored: %v", f.Name, err)
		}
	}
	for call, want := range map[string]string{
		`public.quality_history_money_minor('R$ 1.234,56')::text`: "123456",
		`public.quality_history_money_minor('12.34')::text`:       "",
		`public.quality_history_unknown_paid('R$ -')::text`:       "true",
		`public.quality_history_unknown_paid('R$ 10,00')::text`:   "false",
	} {
		var got string
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(%s, '')`, call)).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q err=%v; want %q", call, got, err, want)
		}
	}
}

func TestCapacityUpgradeKeepsStationsAndJobs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	previous := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name >= "000328" && name < "000333" {
			continue
		}
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	if _, err := Apply(ctx, dsn, previous); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `
		INSERT INTO directory_stations(id,display_name,legal_name,state,municipality_code) VALUES
		 ('00000000-0000-0000-0000-000000000001','Posto Aurora','AURORA 12345678901 COMBUSTIVEIS','MT','5107925'),
		 ('00000000-0000-0000-0000-000000000002','Posto Sem Razao',NULL,'MT','5107925');
		INSERT INTO job_queue(id,kind,dedupe_key,status) VALUES
		 ('00000000-0000-0000-0000-000000000003','synthetic','schedule:x:1','done')`); err != nil {
		t.Fatal(err)
	}
	// Existing companies reach the platform index with their own facts. The
	// replica role skips the composition guards of a real onboarding.
	if _, err := conn.Exec(ctx, `BEGIN; SET LOCAL session_replication_role=replica;
		INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason) VALUES
		 ('00000000-0000-0000-0000-0000000000a1',true,'Synthetic pilot','UTC','{OTHER}','PENDING_SETUP',''),
		 ('00000000-0000-0000-0000-0000000000a2',true,'Synthetic demonstration','UTC','{OTHER}','ACTIVE',''),
		 ('00000000-0000-0000-0000-0000000000a3',false,NULL,NULL,NULL,NULL,NULL);
		INSERT INTO org_onboarding_commands(org_id,operation_id,kind,actor_id,request_hash,unit_id,employee_id,membership_id,assignment_id,terms_version,terms_digest,terms_kind,result_revision)
		SELECT v.org::uuid,gen_random_uuid(),'CREATED',gen_random_uuid(),repeat('a',64),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),v.version,v.digest,v.kind,1
		FROM (VALUES ('00000000-0000-0000-0000-0000000000a1','enterprise-free-pilot-v1','0597f572941e5079298a99bcf170329a67a51335c4194679e1612ace6254fe78','PILOT'),
		 ('00000000-0000-0000-0000-0000000000a2','enterprise-synthetic-dpa-v1','590cc4cf31e1909ac9baacb76092897f3dba07b95719953b0f4588b51348f8b3','SYNTHETIC')) v(org,version,digest,kind);
		INSERT INTO org_capabilities(org_id,capability,enabled) VALUES('00000000-0000-0000-0000-0000000000a2','organizations',true);
		COMMIT`); err != nil {
		t.Fatal(err)
	}
	applied, err := Apply(ctx, dsn, dbmigrations.Files)
	if err != nil || len(applied) != 5 || applied[0] != "000328" || applied[4] != "000332" {
		t.Fatalf("upgrade %v %v", applied, err)
	}
	var index string
	if err := conn.QueryRow(ctx, `SELECT string_agg(right(org_id::text,2)||':'||state||':'||pilot||':'||approved,' ' ORDER BY org_id) FROM org_platform_index`).Scan(&index); err != nil ||
		index != "a1:PENDING_SETUP:true:false a2:ACTIVE:false:true a3:UNINITIALIZED:false:false" {
		t.Fatalf("platform index %q err=%v", index, err)
	}
	var forced int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE oid IN ('organizations'::regclass,'org_onboarding_commands'::regclass,'org_capabilities'::regclass) AND relrowsecurity AND relforcerowsecurity`).Scan(&forced); err != nil || forced != 3 {
		t.Fatalf("company isolation not restored: %d err=%v", forced, err)
	}
	for id, want := range map[int]string{1: "Posto Aurora\nAURORA  COMBUSTIVEIS", 2: "Posto Sem Razao\n"} {
		var got string
		if err := conn.QueryRow(ctx, `SELECT public_search_name FROM directory_stations WHERE id=$1`, fmt.Sprintf("00000000-0000-0000-0000-%012d", id)).Scan(&got); err != nil || got != want {
			t.Fatalf("station %d: %q err=%v", id, got, err)
		}
	}
	// The derived name follows the official one.
	var renamed string
	if err := conn.QueryRow(ctx, `UPDATE directory_stations SET display_name='Posto Boreal' WHERE legal_name IS NULL RETURNING public_search_name`).Scan(&renamed); err != nil || renamed != "Posto Boreal\n" {
		t.Fatalf("renamed %q err=%v", renamed, err)
	}
	var jobs int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM job_queue`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("jobs %d err=%v", jobs, err)
	}
	if again, err := Apply(ctx, dsn, dbmigrations.Files); err != nil || len(again) != 0 {
		t.Fatalf("replay %v %v", again, err)
	}
}
