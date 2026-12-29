//go:build integration

package migrate

import (
	"context"
	"fmt"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// BenchmarkFiscalReads isolates query time from migrations and row seeding.
// Use the normal role and forced row security, including the query sentinel.
func BenchmarkFiscalReads(b *testing.B) {
	ctx := b.Context()
	dsn := freshDB(b, testDSN(b))
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		b.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer conn.Close(context.Background())
	run := func(sql string, args ...any) {
		b.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			b.Fatal(err)
		}
	}
	const org = "00000000-0000-4000-8000-000000000523"
	const member = "00000000-0000-4000-8000-000000000101"
	run("SELECT set_config('anpfuel.org_id',$1,false)", org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES($1,true,'Synthetic','UTC','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state)
		VALUES($1,$2,$2,'EXISTING_ACCOUNT','INVITED')`, org, member)
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		SELECT $1,op,$2,'fiscal.entry.posted','fiscal.entry',op,repeat('a',64)
		FROM (SELECT ('00000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid op FROM generate_series(1,20000) i) audits`, org, member)
	run(`INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,
		quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone)
		SELECT $1,('00000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,$2,
		 'PART-'||lpad((i%1000)::text,4,'0'),'UN',rev+1,'PURCHASE',1000*rev,500*rev,1000*(rev+1),500*(rev+1),0,0,0,0,
		 '2026-02-01T00:00:00Z'::timestamptz + i*interval '1 second','2026-02-01','UTC'
		FROM (SELECT i,(i-1)/1000 rev FROM generate_series(1,20000) i) stock`, org, member)
	run("ANALYZE org_fiscal_entries")
	role := fmt.Sprintf("fiscal_bench_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{role}.Sanitize()
	run("CREATE ROLE " + quoted + " NOLOGIN NOSUPERUSER NOBYPASSRLS")
	defer func() {
		if _, err := conn.Exec(context.Background(), "RESET ROLE; DROP OWNED BY "+quoted+"; DROP ROLE "+quoted); err != nil {
			b.Error(err)
		}
	}()
	if ok, err := GrantRuntime(ctx, dsn, roles.RuntimeGrants, role); err != nil || !ok {
		b.Fatalf("runtime grants: %v %v", ok, err)
	}
	run("SET ROLE " + quoted)
	q := fiscal.New(conn)
	at := pgtype.Timestamptz{Time: time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC), Valid: true}
	start := pgtype.Date{Time: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	for b.Loop() {
		rows, err := q.FiscalItems(ctx, fiscal.FiscalItemsParams{OrgID: org, AsOf: at})
		if err != nil || len(rows) != 101 || rows[0].SequenceNo != 20 || rows[100].QuantityAfter != 20000 || rows[0].ValueAfter != 10000 {
			b.Fatal("inventory", err)
		}
		entries, err := q.FiscalRecent(ctx, fiscal.FiscalRecentParams{OrgID: org, BeforeAt: at, BeforeID: "00000000-0000-0000-0000-000000000000"})
		if err != nil || len(entries) != 101 || entries[0].OperationID != "00000000-0000-4000-8000-000000020000" {
			b.Fatal("journal", err)
		}
		report, err := q.FiscalReport(ctx, fiscal.FiscalReportParams{OrgID: org, MonthStart: start})
		if err != nil || report.Entries != 20000 || report.Result != "0" || report.OpenDrafts != 0 {
			b.Fatal("report", err)
		}
	}
}
