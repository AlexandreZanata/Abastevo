//go:build integration

package migrate

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// 000356 (B-BR-EMP-820..829) meets approved expenses and statements typed by
// hand: a failed step leaves nothing behind, a retry changes no stored row,
// trigger, function or view, and nothing is owed until a person says so.
func TestPayableMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const upgrade = "000356_organization_supplier_payables.sql"
	dsn := freshDB(t, testDSN(t))
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	var body []byte
	for _, name := range files {
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		if name < upgrade {
			chain[name] = &fstest.MapFile{Data: raw}
		} else if name == upgrade {
			body = raw
		}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	text := func(query string) (out string) {
		t.Helper()
		if err := conn.QueryRow(ctx, query).Scan(&out); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return out
	}
	run := func(statement string) {
		t.Helper()
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	// Only the rows' own rules matter here, not the records they refer to.
	run(`SET session_replication_role=replica`)
	const org, zero = `'00000000-0000-4000-8000-000000000356'::uuid`, `'00000000-0000-4000-8000-0000000000`
	run(`INSERT INTO org_payable_statements(org_id,id,operation_id,kind,reference_code,period_month,payable_ids_json,total_centavos,settled_centavos,state)
	 VALUES(` + org + `,` + zero + `f1',` + zero + `f2','SUPPLIER_INVOICE','A-1','2026-01','[]',900,0,'OPEN')`)
	for id, amount := range map[string]string{"0a": "250", "0b": "4000"} {
		run(`INSERT INTO org_expenses(org_id,id,origin_kind,source_id,source_revision,operation_id,payload_digest,asset_id,author_membership_id,author_employee_id,enrollment_id,category,
		 paid_centavos,company_centavos,payer,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,reporting_day,reporting_zone,reporting_source,review_state,revision)
		 VALUES(` + org + `,` + zero + id + `','DIRECT',` + zero + id + `',1,` + zero + id + `','sha256:` + strings.Repeat("a", 64) + `',` + zero + `01',` + zero + `02',` + zero + `03',` + zero + `04','TOLL',
		 ` + amount + `,` + amount + `,'COMPANY','2026-01-02T12:00:00Z',0,'America/Sao_Paulo',-10800,'2026-01-02','America/Sao_Paulo','organization','SUBMITTED',1)`)
		run(`INSERT INTO org_expense_review_entries(org_id,expense_id,sequence,kind,revision,state,reason,actor_membership_id,operation_id,category,payer,paid_centavos,company_centavos)
		 VALUES(` + org + `,` + zero + id + `',3,'APPROVE',1,'APPROVED','',` + zero + `02',` + zero + id + `','TOLL','COMPANY',` + amount + `,` + amount + `)`)
	}
	stored := `SELECT (SELECT string_agg(row_to_json(r)::text,'|' ORDER BY id) FROM org_expenses r)||(SELECT string_agg(row_to_json(r)::text,'|' ORDER BY expense_id) FROM org_expense_review_entries r)||(SELECT string_agg(row_to_json(r)::text,'|') FROM org_payable_statements r)`
	// Every function, view and trigger that existed before the step.
	older := `SELECT (SELECT string_agg(md5(pg_get_functiondef(p.oid)),'' ORDER BY p.oid) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.prokind='f' AND p.proname LIKE 'org\_%' AND p.proname NOT LIKE 'org\_payable\_%')
	 ||(SELECT string_agg(md5(pg_get_viewdef(c.oid)),'' ORDER BY c.oid) FROM pg_class c WHERE c.relkind='v' AND c.relname LIKE 'org\_%' AND c.relname NOT IN('org_payables','org_company_costs'))
	 ||(SELECT string_agg(md5(pg_get_triggerdef(g.oid)),'' ORDER BY g.oid) FROM pg_trigger g WHERE NOT g.tgisinternal AND g.tgrelid::regclass::text NOT IN('org_payable_entries','org_payable_lines'))`
	objects := `SELECT concat_ws(' ',to_regclass('org_company_costs') IS NOT NULL,to_regclass('org_payable_entries') IS NOT NULL,to_regclass('org_payable_lines') IS NOT NULL,to_regclass('org_payables') IS NOT NULL,
	 to_regproc('org_payable_source') IS NOT NULL,to_regproc('org_payable_line_source') IS NOT NULL,to_regproc('org_payable_complete') IS NOT NULL)`
	before, definitions := text(stored), text(older)
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the broken step was accepted")
	}
	if got := text(objects); got != "f f f f f f f" {
		t.Fatalf("a failed step left %s", got)
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if got := text(objects); got != "t t t t t t t" {
		t.Fatalf("created %s", got)
	}
	if text(stored) != before || text(older) != definitions {
		t.Fatal("the upgrade changed stored records or their rules")
	}
	if got := text(`SELECT count(*)::text||' '||(SELECT string_agg(cost_centavos::text,',' ORDER BY cost_centavos) FROM org_company_costs) FROM org_payables`); got != "0 250,4000" {
		t.Fatalf("payables and costs after the upgrade: %s", got)
	}

	const entry = `INSERT INTO org_payable_entries(org_id,actor_membership_id,payable_id,sequence,id,kind,supplier_id,document_number,due_on,line_count,amount_centavos,paid_on,method,note,reversed_id) VALUES(` + org + `,` + zero + `02',` + zero + `d1',`
	run(entry + `1,` + zero + `d1','RECORDED',` + zero + `51','NF 1','2026-02-10',2,NULL,NULL,NULL,'',NULL)`)
	run(`INSERT INTO org_payable_lines(org_id,payable_id,position,expense_id) VALUES(` + org + `,` + zero + `d1',1,` + zero + `0a'),(` + org + `,` + zero + `d1',2,` + zero + `0b')`)
	run(entry + `2,` + zero + `d2','PAYMENT',NULL,NULL,NULL,NULL,1000,'2026-01-05','BANK_SLIP','',NULL)`)
	balance := `SELECT concat_ws(' ',owed_centavos,paid_centavos,cancelled,entries,first_day) FROM org_payables`
	if got := text(balance); got != "4250 1000 f 2 2026-01-02" {
		t.Fatalf("balance %s", got)
	}
	// The shape of each kind holds even where the guard is off.
	for name, values := range map[string]string{
		"record without a supplier":    `1,` + zero + `d1','RECORDED',NULL,'',NULL,1,NULL,NULL,NULL,'',NULL`,
		"record of no expense":         `1,` + zero + `d1','RECORDED',` + zero + `51','',NULL,0,NULL,NULL,NULL,'',NULL`,
		"record that is a payment":     `1,` + zero + `d1','RECORDED',` + zero + `51','',NULL,1,5,'2026-01-05','PIX','',NULL`,
		"number of two lines":          `1,` + zero + `d1','RECORDED',` + zero + `51',E'1\n2',NULL,1,NULL,NULL,NULL,'',NULL`,
		"due day of another century":   `1,` + zero + `d1','RECORDED',` + zero + `51','','2126-01-01',1,NULL,NULL,NULL,'',NULL`,
		"payment without a day":        `3,` + zero + `d3','PAYMENT',NULL,NULL,NULL,NULL,5,NULL,'PIX','',NULL`,
		"payment through the payroll":  `3,` + zero + `d3','PAYMENT',NULL,NULL,NULL,NULL,5,'2026-01-05','PAYROLL','',NULL`,
		"payment of nothing":           `3,` + zero + `d3','PAYMENT',NULL,NULL,NULL,NULL,0,'2026-01-05','PIX','',NULL`,
		"payment with a due day":       `3,` + zero + `d3','PAYMENT',NULL,NULL,'2026-02-10',NULL,5,'2026-01-05','PIX','',NULL`,
		"reversal of nothing":          `3,` + zero + `d3','REVERSAL',NULL,NULL,NULL,NULL,5,'2026-01-05','PIX','Synthetic',NULL`,
		"reversal without a reason":    `3,` + zero + `d3','REVERSAL',NULL,NULL,NULL,NULL,5,'2026-01-05','PIX','',` + zero + `d2'`,
		"cancellation without reason":  `3,` + zero + `d3','CANCELLATION',NULL,NULL,NULL,NULL,NULL,NULL,NULL,'',NULL`,
		"cancellation with an amount":  `3,` + zero + `d3','CANCELLATION',NULL,NULL,NULL,NULL,5,NULL,NULL,'Synthetic',NULL`,
		"second record of one payable": `3,` + zero + `d1','RECORDED',` + zero + `51','',NULL,1,NULL,NULL,NULL,'',NULL`,
	} {
		_, err := conn.Exec(ctx, entry+values+`)`)
		if err == nil || !strings.Contains(err.Error(), "23514") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Row security covers the tables and, through them, both views.
	if got := text(`SELECT count(*)::text FROM pg_class WHERE relname IN('org_payable_entries','org_payable_lines') AND relrowsecurity AND relforcerowsecurity`); got != "2" {
		t.Fatalf("row security %s", got)
	}
	if got := text(`SELECT count(*)::text FROM pg_class WHERE relname IN('org_payables','org_company_costs') AND reloptions @> ARRAY['security_invoker=true']`); got != "2" {
		t.Fatalf("views that keep row security: %s", got)
	}
}
