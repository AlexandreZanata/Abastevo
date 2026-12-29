//go:build integration

package migrate

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B-BR-FIS-200..206 and 208. Upgrade a populated journal. The earlier rows
// keep their value and stay under the default key, the earlier insert keeps
// working, and the database alone keeps two establishments apart.
func TestFiscalEstablishmentUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const first, second = "000650_fiscal_establishments.sql", "000651_fiscal_client_establishments.sql"
	chain := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file < first {
			raw, readErr := fs.ReadFile(dbmigrations.Files, file)
			if readErr != nil {
				t.Fatal(readErr)
			}
			chain[file] = &fstest.MapFile{Data: raw}
		}
	}
	if _, applyErr := Apply(ctx, dsn, chain); applyErr != nil {
		t.Fatal(applyErr)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	refuse := func(code, sql string, args ...any) {
		t.Helper()
		var pg *pgconn.PgError
		if _, err := conn.Exec(ctx, sql, args...); !errors.As(err, &pg) || pg.Code != code {
			t.Fatalf("expected %s for %s, got %v", code, sql, err)
		}
	}
	const org, member = "00000000-0000-4000-8000-000000000650", "00000000-0000-4000-8000-000000000651"
	id := func(n byte) string {
		return "00000000-0000-4000-8000-0000000065" + string("0123456789abcdef"[n/16]) + string("0123456789abcdef"[n%16])
	}
	run("SELECT set_config('anpfuel.org_id',$1,false)", org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES($1,true,'Synthetic','UTC','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-fiscal-places','active')`, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state,account_id) VALUES($1,$2,$2,'EXISTING_ACCOUNT','INVITED',$2)`, org, member)
	for n := byte(0); n < 60; n++ {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.ledger','fiscal',$2,repeat('a',64))`, org, id(n), member)
	}
	const entry = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,recorded_at,reporting_day,reporting_zone,
		sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment)
		VALUES ($1,$2,$3,'FILTER','UN','2026-12-01T12:00:00Z','2026-12-01','UTC',`
	run(entry+`1,'PURCHASE',0,0,2000,1000,0,0,0,0)`, org, id(1), member)
	run(entry+`2,'SALE',2000,1000,1000,500,900,500,0,0)`, org, id(2), member)
	run("SET session_replication_role='replica'") // The grant needs no role assignment here.
	run(`INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at)
		VALUES($1,$2,$3,$3,$3,decode(repeat('5a',32),'hex'),'{ledger.read}',statement_timestamp(),statement_timestamp()+interval '30 days')`, org, id(3), member)
	run("SET session_replication_role='origin'")
	answer := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := conn.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatal(sql, err)
		}
		return out
	}
	const legacy = `SELECT jsonb_agg(jsonb_build_array(operation_id,kind,sku,sequence_no,quantity_after,value_after,revenue,cost,recorded_at) ORDER BY operation_id)::text FROM org_fiscal_entries`
	const rules = `SELECT string_agg(conrelid::regclass||conname||pg_get_constraintdef(oid),' ' ORDER BY conrelid::regclass::text,conname) FROM pg_constraint WHERE conrelid::regclass::text LIKE '%fiscal%'`
	before := answer(legacy)
	for _, file := range []string{first, second} {
		body, readErr := fs.ReadFile(dbmigrations.Files, file)
		if readErr != nil {
			t.Fatal(readErr)
		}
		known := answer(rules)
		chain[file] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
		var pg *pgconn.PgError
		if _, applyErr := Apply(ctx, dsn, chain); !errors.As(applyErr, &pg) || pg.Code != "22012" {
			t.Fatal("expected the forced failure", file, applyErr)
		}
		if answer(rules) != known {
			t.Fatal("a failed migration left a trace", file)
		}
		chain[file] = &fstest.MapFile{Data: body}
		if ids, applyErr := Apply(ctx, dsn, chain); applyErr != nil || len(ids) != 1 {
			t.Fatal("retry", file, ids, applyErr)
		}
		if answer(legacy) != before || answer(rules) == known {
			t.Fatal("upgrade state", file)
		}
	}
	const zero = "00000000-0000-0000-0000-000000000000"
	if got := answer(`SELECT string_agg(DISTINCT establishment_id::text||coalesce(establishment_ref::text,'-')||coalesce(transfer_id::text,'-'),' ') FROM org_fiscal_entries`); got != zero+"--" {
		t.Fatal("earlier postings", got)
	}

	// The release before this one still appends to the default pool.
	run(entry+`3,'PURCHASE',1000,500,2000,1100,0,0,0,0)`, org, id(4), member)
	// Two places, one company. A second company has its own.
	const entity, home, branch = "00000000-0000-4000-8000-000000000652", "00000000-0000-4000-8000-000000000653", "00000000-0000-4000-8000-000000000654"
	run("SET session_replication_role='replica'") // Only the declarations are seeded without their commands.
	run(`INSERT INTO org_legal_entities(org_id,id,kind,legal_name,identifier,state) VALUES($1,$2,'COMPANY','Synthetic','ZZTEST00','DECLARED')`, org, entity)
	run(`INSERT INTO org_establishments(org_id,id,legal_entity_id,cnpj) VALUES($1,$2,$4,'ZZTEST00000101'),($1,$3,$4,'ZZTEST00000292')`, org, home, branch, entity)
	run("SET session_replication_role='origin'")

	placed := strings.Replace(entry, "expense,adjustment)", "expense,adjustment,establishment_id,transfer_id,original_id)", 1)
	at := func(sku string, tail string) string {
		return strings.Replace(placed, "'FILTER'", "'"+sku+"'", 1) + tail
	}
	run(at("FILTER", `1,'PURCHASE',0,0,3000,900,0,0,0,0,$4,NULL,NULL)`), org, id(5), member, branch)
	refuse("23503", at("OTHER", `1,'PURCHASE',0,0,1,1,0,0,0,0,$4,NULL,NULL)`), org, id(6), member, id(59))
	refuse("23505", at("FILTER", `1,'PURCHASE',0,0,3000,900,0,0,0,0,$4,NULL,NULL)`), org, id(6), member, branch)
	// A release without establishments would continue the newest number of any
	// pool. The chain of the pool refuses it.
	refuse("23514", entry+`5,'PURCHASE',3000,900,4000,1000,0,0,0,0)`, org, id(6), member)
	refuse("23514", entry+`4,'SALE',3000,900,2000,600,1,300,0,0)`, org, id(6), member)
	refuse("23514", at("LATE", `1,'SALE',1000,100,0,0,1,100,0,0,$4,NULL,NULL)`), org, id(6), member, branch)
	refuse("23514", at("FILTER", `2,'REVERSAL',3000,900,2000,600,0,0,0,0,$4,NULL,'`+id(4)+`')`), org, id(6), member, branch)

	// A transfer has two equal and opposite sides at commit, or none.
	const out = `4,'TRANSFER',2000,1100,1000,550,0,0,0,0,'` + zero + `',$4,NULL)`
	refuse("23514", at("FILTER", out), org, id(7), member, id(7))
	pair := func(code, one, other string) {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, at("FILTER", one), org, id(7), member, id(7)); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, at("FILTER", other), org, id(8), member, id(7)); err != nil {
			t.Fatal(err)
		}
		var pg *pgconn.PgError
		if err := tx.Commit(ctx); code == "" && err != nil || code != "" && (!errors.As(err, &pg) || pg.Code != code) {
			t.Fatal(code, other, err)
		}
	}
	in := func(quantity, value string) string {
		return `2,'TRANSFER',3000,900,` + quantity + `,` + value + `,0,0,0,0,'` + branch + `',$4,NULL)`
	}
	pair("23514", out, in("4000", "1449")) // One centavo is lost.
	pair("23514", out, in("4001", "1450"))
	refuse("23514", at("FILTER", `4,'TRANSFER',2000,1100,1000,550,10,0,0,-10,'`+zero+`',$4,NULL)`), org, id(7), member, id(7))
	refuse("23514", at("FILTER", `4,'TRANSFER',2000,1100,1000,550,0,0,0,0,'`+zero+`',$4,NULL)`), org, id(7), member, nil)
	pair("", out, in("4000", "1450"))
	// One side is never undone alone.
	refuse("23514", at("FILTER", `5,'REVERSAL',1000,550,2000,1100,0,0,0,0,'`+zero+`',$4,'`+id(7)+`')`), org, id(9), member, id(9))
	refuse("23514", at("FILTER", `5,'REVERSAL',1000,550,2000,1100,0,0,0,0,'`+zero+`',$4,'`+id(7)+`')`), org, id(9), member, nil)

	const choice = `INSERT INTO org_fiscal_default_establishments(org_id,establishment_id,operation_id,actor_membership_id) VALUES($1,$2,$3,$4)`
	refuse("23514", choice, org, zero, id(10), member)
	refuse("23503", choice, org, id(59), id(10), member)
	run(choice, org, home, id(10), member)
	refuse("23505", choice, org, branch, id(11), member)

	// B-BR-FIS-208. Every earlier grant has no list.
	if got := answer(`SELECT coalesce(establishment_ids::text,'-') FROM org_fiscal_clients`); got != "-" {
		t.Fatal("earlier grant", got)
	}
	const grant = `INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at,establishment_ids)
		VALUES($1,$2,$3,$3,$3,decode(repeat('5b',32),'hex'),'{ledger.read}',statement_timestamp(),statement_timestamp()+interval '30 days',$4::text::uuid[])`
	for _, bad := range []string{"{}", "{NULL}", "{" + zero + "}", "{{" + home + "},{" + branch + "}}", "{" + strings.TrimSuffix(strings.Repeat(home+",", 21), ",") + "}"} {
		refuse("23514", grant, org, id(12), member, bad)
	}
	run("SET session_replication_role='replica'")
	run(grant, org, id(12), member, "{"+branch+"}")
	run("SET session_replication_role='origin'")

	// The runtime role reads and adds rows of its own company only.
	run("CREATE ROLE fiscal_places_probe")
	defer func() {
		_, _ = conn.Exec(context.Background(), "RESET ROLE; DROP OWNED BY fiscal_places_probe; DROP ROLE fiscal_places_probe")
	}()
	run("GRANT USAGE ON SCHEMA public TO fiscal_places_probe")
	run("GRANT SELECT,INSERT ON org_fiscal_default_establishments TO fiscal_places_probe")
	run("SET ROLE fiscal_places_probe")
	const seen = `SELECT count(*)::text FROM org_fiscal_default_establishments`
	if answer(seen) != "1" {
		t.Fatal("own row hidden")
	}
	run("SELECT set_config('anpfuel.org_id',$1,false)", id(58))
	if answer(seen) != "0" {
		t.Fatal("row of another company")
	}
	refuse("42501", choice, org, home, id(11), member)
	refuse("42501", "UPDATE org_fiscal_default_establishments SET establishment_id=establishment_id")
	refuse("42501", "DELETE FROM org_fiscal_default_establishments")
}
