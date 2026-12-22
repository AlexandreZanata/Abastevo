//go:build integration

package migrate

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// 000338 (B-BR-EMP-666) meets stored expenses: a failed step leaves nothing
// behind, and a retry turns what was already approved into what is owed
// without touching one stored row.
func TestReimbursementMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const upgrade = "000338_organization_reimbursements.sql"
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
	// Only the rows' own rules matter here, not the records they refer to.
	if _, err := conn.Exec(ctx, `SET session_replication_role=replica`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO org_expenses(org_id,id,origin_kind,source_id,source_revision,operation_id,payload_digest,asset_id,author_membership_id,author_employee_id,
		  enrollment_id,category,paid_centavos,company_centavos,payer,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,reporting_day,reporting_zone,reporting_source,review_state,revision)
		 SELECT '00000000-0000-4000-8000-000000000338',id::uuid,'DIRECT',id::uuid,1,id::uuid,'sha256:'||repeat('a',64),'00000000-0000-4000-8000-000000000001','00000000-0000-4000-8000-000000000002',
		  '00000000-0000-4000-8000-000000000003','00000000-0000-4000-8000-000000000004','TOLL',900,700,payer,'2026-01-02T12:00:00Z',0,'America/Sao_Paulo',-10800,'2026-01-02','America/Sao_Paulo','organization','SUBMITTED',1
		 FROM (VALUES('00000000-0000-4000-8000-00000000000a','EMPLOYEE'),('00000000-0000-4000-8000-00000000000b','EMPLOYEE'),('00000000-0000-4000-8000-00000000000c','COMPANY')) v(id,payer)`,
		`INSERT INTO org_expense_review_entries(org_id,expense_id,sequence,revision,kind,state,reason,actor_membership_id,operation_id,category,payer,paid_centavos,company_centavos)
		 SELECT org_id,id,3,1,'APPROVE','APPROVED','','00000000-0000-4000-8000-000000000005',gen_random_uuid(),category,payer,paid_centavos,company_centavos FROM org_expenses
		 WHERE id<>'00000000-0000-4000-8000-00000000000b'`,
	} {
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	stored := `SELECT (SELECT string_agg(row_to_json(e)::text,'|' ORDER BY id) FROM org_expenses e)||(SELECT string_agg(row_to_json(r)::text,'|' ORDER BY expense_id) FROM org_expense_review_entries r)`
	objects := `SELECT concat_ws(' ',to_regclass('org_reimbursement_entries') IS NOT NULL,to_regclass('org_reimbursements') IS NOT NULL,to_regproc('org_reimbursement_source') IS NOT NULL)`
	before := text(stored)
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the broken step was accepted")
	}
	if got := text(objects); got != "f f f" {
		t.Fatalf("a failed step left %s", got)
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if got := text(objects); got != "t t t" {
		t.Fatalf("created %s", got)
	}
	if after := text(stored); after != before {
		t.Fatalf("the upgrade changed stored expenses:\n%s\n%s", before, after)
	}
	if got := text(`SELECT string_agg(right(expense_id::text,1)||' '||due_centavos||' '||paid_centavos||' '||entries,'|' ORDER BY expense_id) FROM org_reimbursements`); got != "a 700 0 0|b 0 0 0" {
		t.Fatalf("owed %s", got)
	}
	// Row security covers the table and, through it, the view.
	if got := text(`SELECT (relrowsecurity AND relforcerowsecurity)::text FROM pg_class WHERE oid='org_reimbursement_entries'::regclass`); got != "true" {
		t.Fatalf("row security %s", got)
	}
}
