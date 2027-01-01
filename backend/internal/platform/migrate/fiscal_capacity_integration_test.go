//go:build integration

package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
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
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		SELECT $1,op,$2,'fiscal.cash.recorded','fiscal.cash',op,repeat('b',64)
		FROM (SELECT ('00000000-0000-4000-8001-'||lpad(i::text,12,'0'))::uuid op FROM generate_series(1,20000) i) audits`, org, member)
	run(`INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,
		amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
		SELECT org_id,replace(operation_id::text,'-8000-','-8001-')::uuid,operation_id,$2,1,'SETTLE','PIX','OUT',250,
		 lpad(right(operation_id::text,12),64,'0'),recorded_at+interval '1 second',reporting_day,reporting_zone
		FROM org_fiscal_entries WHERE org_id=$1`, org, member)
	run("ANALYZE org_fiscal_cash")
	run("ANALYZE org_fiscal_entries")
	role := fmt.Sprintf("fiscal_bench_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{role}.Sanitize()
	run("CREATE ROLE " + quoted + " NOLOGIN NOSUPERUSER NOBYPASSRLS")
	defer func() {
		if _, err := conn.Exec(context.Background(), "RESET ROLE; DROP OWNED BY "+quoted+"; DROP ROLE "+quoted); err != nil {
			b.Error(err)
		}
	}()
	if change, err := GrantRuntime(ctx, dsn, roles.RuntimeGrants, roles.ServedGrants, role); err != nil || !change.Applied {
		b.Fatalf("runtime grants: %v %v", change, err)
	}
	run("SET ROLE " + quoted)
	q := fiscal.New(conn)
	at := pgtype.Timestamptz{Time: time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC), Valid: true}
	start := pgtype.Date{Time: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	// B-BR-FIS-044. Position 1,000 is beyond the initial inventory
	// page. The journal head must be returned without walking the list.
	b.Run("stock-lookup", func(b *testing.B) {
		key := fiscal.FiscalBalanceParams{OrgID: org, EstablishmentID: site.Default, Sku: "PART-0999"}
		for b.Loop() {
			item, err := q.FiscalBalance(ctx, key)
			if err != nil || item.Unit != "UN" || item.SequenceNo != 20 || item.QuantityAfter != 20000 || item.ValueAfter != 10000 {
				b.Fatal("lookup of the last SKU", err)
			}
		}
	})
	b.Run("inventory-journal-report", func(b *testing.B) {
		for b.Loop() {
			rows, err := q.FiscalItems(ctx, fiscal.FiscalItemsParams{OrgID: org, EstablishmentID: site.Default, AsOf: at})
			if err != nil || len(rows) != 101 || rows[0].SequenceNo != 20 || rows[100].QuantityAfter != 20000 || rows[0].ValueAfter != 10000 {
				b.Fatal("inventory", err)
			}
			entries, err := q.FiscalRecent(ctx, fiscal.FiscalRecentParams{OrgID: org, EstablishmentID: site.Default, AsOf: at, BeforeAt: at, BeforeID: "00000000-0000-0000-0000-000000000000"})
			if err != nil || len(entries) != 101 || entries[0].OperationID != "00000000-0000-4000-8000-000000020000" {
				b.Fatal("journal", err)
			}
			report, err := q.FiscalReport(ctx, fiscal.FiscalReportParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start})
			if err != nil || report.Entries != 20000 || report.Result != "0" || report.OpenDrafts != 0 {
				b.Fatal("report", err)
			}
		}
	})
	base := fiscal.FiscalCashAccountsParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start, AsOf: at, BeforeAt: at, BeforeID: "00000000-0000-0000-0000-000000000000"}
	// B-BR-FIS-036. Match twenty distinct obligations out of twenty
	// thousand without rescanning every monthly account for each one.
	b.Run("statement-20", func(b *testing.B) {
		params := fiscal.FiscalStatementCandidatesParams{OrgID: org, AsOf: at}
		for i := 1; i <= 20; i++ {
			params.Digests = append(params.Digests, fmt.Sprintf("%064d", i*999))
		}
		for b.Loop() {
			events, err := q.FiscalStatementCandidates(ctx, params)
			if err != nil || len(events) != 20 {
				b.Fatal("statement candidates", err)
			}
			sources := fiscal.FiscalCashAccountsParams{OrgID: org, EstablishmentID: site.Default, AsOf: at, BeforeAt: at, BeforeID: base.BeforeID}
			for _, event := range events {
				if event.Kind != "SETTLE" || event.Direction != "OUT" || event.AmountCentavos != 250 {
					b.Fatal("statement flow")
				}
				sources.EntryIds = append(sources.EntryIds, event.EntryID)
			}
			items, err := q.FiscalCashAccounts(ctx, sources)
			if err != nil || len(items) != 20 || items[0].Payable != "5000" || items[0].AllUnmatched != 20 {
				b.Fatal("statement positions", err)
			}
		}
	})
	// B-BR-FIS-043. The API authenticates totals on the first page and
	// continues at the last visible sorting key, even deep in the month.
	for _, later := range []bool{false, true} {
		params := fiscal.FiscalCashMovementsParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start, AsOf: at,
			BeforeDay: "2026-03-01", BeforeAt: at, BeforeID: base.BeforeID, Continuation: later,
			Direction: "OUT", Method: "PIX", PendingOnly: true}
		name, first := "cash-movements-month", "00000000-0000-4000-8000-000000020000"
		if later {
			name, first = "cash-movements-page-201", "00000000-0000-4000-8000-000000010000"
			params.BeforeDay, params.BeforeID = "2026-02-01", "00000000-0000-4000-8001-000000010001"
			params.BeforeAt.Time = start.Time.Add(10002 * time.Second)
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				rows, err := q.FiscalCashMovements(ctx, params)
				if err != nil || len(rows) != 51 || rows[0].EntryID != first || rows[0].Reversed || rows[0].Matched || rows[0].AmountCentavos != 250 {
					b.Fatal("movement order or status", err)
				}
				if !later && (rows[0].Net != "-5000000" || rows[0].Inflow != "0" || rows[0].Outflow != "5000000" || rows[0].Unmatched != 20000) {
					b.Fatal("movement totals")
				}
			}
		})
	}
	b.Run("cash-month", func(b *testing.B) {
		for b.Loop() {
			rows, err := q.FiscalCashAccounts(ctx, base)
			if err != nil || len(rows) != 51 || rows[0].Payable != "5000000" || rows[0].AllUnmatched != 20000 || rows[0].Receivable != "0" {
				b.Fatal("cash summary", err)
			}
			flows, err := q.FiscalCashFlows(ctx, fiscal.FiscalCashFlowsParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start, AsOf: at})
			if err != nil || flows.Net != "-5000000" {
				b.Fatal("cash flows", err)
			}
		}
	})
	b.Run("cash-page-201", func(b *testing.B) {
		params := base
		params.Continuation = true
		params.BeforeAt.Time = start.Time.Add(10001 * time.Second)
		params.BeforeID = "00000000-0000-4000-8000-000000010001"
		for b.Loop() {
			rows, err := q.FiscalCashAccounts(ctx, params)
			if err != nil || len(rows) != 51 || rows[0].EntryID != "00000000-0000-4000-8000-000000010000" || rows[0].Paid != 250 || rows[0].Unmatched != 1 {
				b.Fatal("cash continuation", err)
			}
		}
	})
	// Leave only 1% open for review. Check the sparse path without
	// changing balances or source rows for the other benchmarks.
	b.Run("cash-movements-sparse", func(b *testing.B) {
		run("BEGIN")
		defer run("ROLLBACK")
		run("RESET ROLE")
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
            SELECT $1,op,$2,'fiscal.cash.recorded','fiscal.cash',op,repeat('c',64)
            FROM (SELECT ('00000000-0000-4000-8002-'||lpad(i::text,12,'0'))::uuid op
             FROM generate_series(1,20000) i WHERE i%100<>0) audits`, org, member)
		run(`INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,original_id,
             method,direction,amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
             SELECT org_id,replace(operation_id::text,'-8001-','-8002-')::uuid,entry_id,$2,2,'MATCH',operation_id,
             method,direction,amount_centavos,'',recorded_at+interval '7 hours',reporting_day,reporting_zone
             FROM org_fiscal_cash WHERE org_id=$1 AND right(operation_id::text,2)<>'00'`, org, member)
		run("ANALYZE org_fiscal_cash")
		run("SET ROLE " + quoted)
		params := fiscal.FiscalCashMovementsParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start, AsOf: at, BeforeDay: "2026-03-01",
			BeforeAt: at, BeforeID: base.BeforeID, PendingOnly: true}
		first, e := q.FiscalCashMovements(ctx, params)
		if e != nil || len(first) != 51 || first[0].Unmatched != 200 || first[0].Net != "-50000" {
			b.Fatal("sparse movement totals", e)
		}
		last := first[49]
		params.Continuation = true
		params.BeforeDay, params.BeforeAt, params.BeforeID = last.MovementDay, last.RecordedAt, last.OperationID
		for b.Loop() {
			page, e := q.FiscalCashMovements(ctx, params)
			if e != nil || len(page) != 51 || page[0].EntryID != "00000000-0000-4000-8000-000000015000" || page[0].Matched {
				b.Fatal("sparse continuation", e)
			}
		}
	})
	b.Run("cash-closure", func(b *testing.B) {
		for b.Loop() {
			if count, err := q.FiscalOpenPayables(ctx, org); err != nil || count != 20000 {
				b.Fatal("closure obligations", count, err)
			}
		}
	})
	run("RESET ROLE")
	seedFiscalAgenda(run, org, member)
	run("ANALYZE org_fiscal_schedules, org_fiscal_entries, org_fiscal_cash")
	run("SET ROLE " + quoted)
	benchmarkFiscalAgenda(b, q, run, org, member)
	b.Run("stock-card", func(b *testing.B) {
		run("RESET ROLE")
		seedStockCard(run, org, member)
		run("ANALYZE org_fiscal_entries")
		run("SET ROLE " + quoted)
		benchmarkStockCard(b, q, org)
	})
	b.Run("expenses", func(b *testing.B) {
		run("RESET ROLE")
		seedExpenseMonth(run, org, member)
		run("ANALYZE org_fiscal_entries")
		run("SET ROLE " + quoted)
		params := fiscal.FiscalReportParams{OrgID: org, EstablishmentID: site.Default, MonthStart: pgtype.Date{Time: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Valid: true}}
		for _, detail := range []bool{false, true} {
			params.IncludeExpenses = detail
			b.Run(fmt.Sprintf("detail-%t", detail), func(b *testing.B) {
				var report fiscal.FiscalReportRow
				for b.Loop() {
					report, err = q.FiscalReport(b.Context(), params)
					if err != nil || report.Entries != 20000 || report.Expense != "11999999999999999" || report.Result != "-11999999999999999" {
						b.Fatal("monthly expense total", err)
					}
				}
				var rows []map[string]string
				if json.Unmarshal([]byte(report.ExpenseBreakdown), &rows) != nil || (!detail && len(rows) != 0) ||
					(detail && (len(rows) != 2 || rows[0]["category"] != "RENT" || rows[0]["net_centavos"] != "5999999999999999" || rows[1]["category"] != "UTILITIES" || rows[1]["net_centavos"] != "6000000000000000")) {
					b.Fatal("expense rows", report.ExpenseBreakdown)
				}
			})
		}
	})
}

// 16k charges and 4k reversals. Deliberately lose a cent in the last
// rent amount so a floating point implementation would fail.
func seedExpenseMonth(run func(string, ...any), org, member string) {
	run(`WITH audit AS (
  INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
  SELECT $1,op,$2,'fiscal.entry.posted','fiscal.entry',op,repeat('e',64)
  FROM (SELECT ('00000000-0000-4000-8010-'||lpad(i::text,12,'0'))::uuid op FROM generate_series(1,20000) i) ids
  RETURNING org_id,operation_id,actor_id
 )
 INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,original_id,
  quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone,expense_category)
 SELECT org_id,operation_id,actor_id,'','',i+100000,CASE WHEN i<=16000 THEN 'EXPENSE' ELSE 'REVERSAL' END,
  CASE WHEN i>16000 THEN ('00000000-0000-4000-8010-'||lpad((i-16000)::text,12,'0'))::uuid END,
  0,0,0,0,0,0,CASE WHEN i>16000 THEN -1000000000000 WHEN i=16000 THEN 999999999999 ELSE 1000000000000 END,0,
  '2026-05-01T00:00:00Z'::timestamptz+i*interval '1 second','2026-05-01','UTC',
  CASE WHEN i>16000 THEN '' WHEN i%2=0 THEN 'RENT' ELSE 'UTILITIES' END
 FROM (SELECT *,right(operation_id::text,12)::int i FROM audit) ids`, org, member)
}

// Of the original 20k partially paid purchases, schedule 12k and then clear
// 2k plans. Schedule half of 2k new receivables. Each view has 11k open lines.
func seedFiscalAgenda(run func(string, ...any), org, member string) {
	run(`WITH audit AS (
		INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		SELECT $1,op,$2,'fiscal.entry.posted','fiscal.entry',op,repeat('c',64)
		FROM (SELECT ('00000000-0000-4000-8002-'||lpad(i::text,12,'0'))::uuid op FROM generate_series(1,2000) i) ids
		RETURNING org_id,operation_id,actor_id
	)
	INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,
		quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone)
	SELECT org_id,operation_id,actor_id,'','',right(operation_id::text,12)::int,'SERVICE',0,0,0,0,500,0,0,0,
		'2026-03-01T00:00:00Z'::timestamptz+right(operation_id::text,12)::int*interval '1 second','2026-03-01','UTC'
	FROM audit`, org, member)
	run(`WITH plans AS (
		SELECT tag,('00000000-0000-4000-'||tag||'-'||lpad(i::text,12,'0'))::uuid op,
			('00000000-0000-4000-'||src||'-'||lpad(i::text,12,'0'))::uuid entry,
			(i-1)/per_day AS d, i+time_shift AS secs
		FROM (VALUES ('8003','8000',1,12000,500,0), ('8004','8002',1,1000,50,12000),
			('8005','8000',10001,12000,500,3000)) v(tag,src,lo,hi,per_day,time_shift)
		CROSS JOIN LATERAL generate_series(lo,hi) i
	), audit AS (
		INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		SELECT $1,op,$2,'fiscal.schedule.recorded','fiscal.schedule',entry,repeat('d',64) FROM plans
		RETURNING org_id,operation_id,actor_id
	)
	INSERT INTO org_fiscal_schedules(org_id,operation_id,entry_id,actor_membership_id,source_revision,schedule_revision,
		face_centavos,due_dates,amounts,cumulative,recorded_at,reporting_day,reporting_zone)
	SELECT org_id,op,entry,actor_id,CASE WHEN tag='8004' THEN 1 ELSE 2 END,CASE WHEN tag='8005' THEN 2 ELSE 1 END,500,
		CASE tag WHEN '8005' THEN '{}'::date[] WHEN '8004' THEN ARRAY[DATE '2026-03-01'+d,DATE '2026-04-01'+d]
			ELSE ARRAY[DATE '2026-02-15',DATE '2026-03-01'+d,DATE '2026-04-01'+d] END,
		CASE tag WHEN '8005' THEN '{}'::bigint[] WHEN '8004' THEN ARRAY[300,200] ELSE ARRAY[100,200,200] END,
		CASE tag WHEN '8005' THEN '{}'::bigint[] WHEN '8004' THEN ARRAY[300,500] ELSE ARRAY[100,300,500] END,
		'2026-03-01T01:00:00Z'::timestamptz+secs*interval '1 second','2026-03-01','UTC'
	FROM plans JOIN audit ON operation_id=op`, org, member)
}

func benchmarkFiscalAgenda(b *testing.B, q *fiscal.Queries, run func(string, ...any), org, member string) {
	ctx := b.Context()
	day := func(month time.Month, d int) pgtype.Date {
		return pgtype.Date{Time: time.Date(2026, month, d, 0, 0, 0, 0, time.UTC), Valid: true}
	}
	minDay := pgtype.Date{Time: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	noDue := pgtype.Date{Valid: true}
	purchase := func(id int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", id) }
	type period struct {
		name                           string
		params                         fiscal.FiscalAgendaParams
		first                          int
		firstDue                       pgtype.Date
		installment                    int32
		net                            int64
		receivable, payable, refreshed string
	}
	opening := func(start, end pgtype.Date, undated bool) fiscal.FiscalAgendaParams {
		return fiscal.FiscalAgendaParams{OrgID: org, EstablishmentID: site.Default, AsOf: pgtype.Timestamptz{Time: day(4, 1).Time, Valid: true},
			StartDay: start, EndDay: end, Undated: undated, AfterDay: noDue, AfterID: "00000000-0000-0000-0000-000000000000"}
	}
	cases := []period{
		{"agenda-month", opening(day(4, 1), day(5, 1), false), 1, day(4, 1), 3, -200, "200000", "2000000", "1999800"},
		{"agenda-overdue", opening(minDay, day(4, 1), false), 1, day(3, 1), 2, -50, "300000", "500000", "499950"},
		{"agenda-undated", opening(minDay, minDay, true), 10001, noDue, 0, -250, "500000", "2500000", "2499750"},
	}
	check := func(b *testing.B, tc period, p fiscal.FiscalAgendaParams, start int, due pgtype.Date, payable string) {
		b.Helper()
		rows, err := q.FiscalAgenda(ctx, p)
		if err != nil || len(rows) != 51 {
			b.Fatalf("%s: expected 50 rows and sentinel, got %d: %v", tc.name, len(rows), err)
		}
		for i, row := range rows {
			if row.EntryID != purchase(start+i) || row.Kind != "PURCHASE" || row.Installment != tc.installment ||
				!row.Due.Valid || !row.Due.Time.Equal(due.Time) || row.Net != tc.net {
				b.Fatalf("%s: unexpected row %d: %+v", tc.name, i, row)
			}
		}
		// The adapter pins opening totals in the cursor. The continuation
		// SELECT only totals its own bounded page and must not replace them.
		if !p.Continuation && (rows[0].Receivable != tc.receivable || rows[0].Payable != payable) {
			b.Fatalf("%s: unexpected receivable/payable %s/%s", tc.name, rows[0].Receivable, rows[0].Payable)
		}
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				check(b, tc, tc.params, tc.first, tc.firstDue, tc.payable)
			}
		})
	}
	// After the opening reads settle the first purchase on page 111. One
	// payment affects both dated views, the other the undated view.
	run(`WITH audit AS (
		INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		SELECT $1,replace(operation_id::text,'-8000-','-8006-')::uuid,$2,'fiscal.cash.recorded',
			'fiscal.cash',operation_id,repeat('e',64) FROM org_fiscal_entries
		WHERE org_id=$1 AND operation_id IN ($3,$4)
		RETURNING org_id,operation_id,actor_id,target_id
	)
	INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,
		amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
	SELECT org_id,operation_id,target_id,actor_id,2,'SETTLE','PIX','OUT',250,
		repeat('f',52)||right(operation_id::text,12),'2026-04-02T00:00:00Z','2026-04-02','UTC' FROM audit`,
		org, member, purchase(5001), purchase(15501))
	for _, tc := range cases {
		params := tc.params
		check(b, tc, params, tc.first, tc.firstDue, tc.payable)
		fresh := params
		fresh.AsOf.Time = day(4, 3).Time
		check(b, tc, fresh, tc.first, tc.firstDue, tc.refreshed)
		// 5,500 prior rows: ten days of 500 purchases and 50 services
		// each, or a contiguous stretch of purchases with no due date.
		params.Continuation = true
		next, due := 5001, noDue
		if params.Undated {
			next = 15501
			params.AfterID = purchase(next - 1)
		} else {
			params.AfterDay = day(tc.firstDue.Time.Month(), 10)
			params.AfterID = "00000000-0000-4000-8002-000000000500"
			params.AfterNumber = tc.installment - 1
			due = day(tc.firstDue.Time.Month(), 11)
		}
		b.Run(tc.name+"-page-111", func(b *testing.B) {
			for b.Loop() {
				check(b, tc, params, next, due, "")
			}
		})
		params.AsOf = fresh.AsOf
		check(b, tc, params, next+1, due, "")
	}
}

// B-BR-FIS-033. Use a single long SKU after the other benchmark cases.
// The last reversal restores the opening balance of the very first buy.
func seedStockCard(run func(string, ...any), org, member string) {
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 SELECT $1,op,$2,'fiscal.entry.posted','fiscal.entry',op,repeat('e',64)
 FROM (SELECT ('00000000-0000-4000-8010-'||lpad(i::text,12,'0'))::uuid op
       FROM generate_series(1,20000) i) a`, org, member)
	run(`INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,original_id,
 quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone)
 SELECT $1,('00000000-0000-4000-8010-'||lpad(i::text,12,'0'))::uuid,$2,'DEEP','UN',i,
 CASE WHEN i<=10000 THEN 'PURCHASE' ELSE 'REVERSAL' END,
 CASE WHEN i>10000 THEN ('00000000-0000-4000-8010-'||lpad((20001-i)::text,12,'0'))::uuid END,
 1000*prior,500*prior,1000*remaining,500*remaining,0,0,0,0,
 '2026-04-01T00:00:00Z'::timestamptz+i*interval '1 second','2026-04-01','UTC'
 FROM (SELECT i,least(i-1,20001-i) prior,least(i,20000-i) remaining FROM generate_series(1,20000) i) a`, org, member)
}

func benchmarkStockCard(b *testing.B, q *fiscal.Queries, org string) {
	for _, tc := range []struct {
		name   string
		newest int64
	}{{"latest-reversals", 20000}, {"middle", 10000}, {"oldest", 50}} {
		b.Run(tc.name, func(b *testing.B) {
			params := fiscal.FiscalStockWindowParams{OrgID: org, EstablishmentID: site.Default, Sku: "DEEP", Oldest: max(1, tc.newest-50), Newest: tc.newest}
			for b.Loop() {
				rows, err := q.FiscalStockWindow(b.Context(), params)
				if err != nil || int64(len(rows)) != params.Newest-params.Oldest+1 {
					b.Fatal("stock window", err)
				}
				for i, row := range rows {
					n := tc.newest - int64(i)
					if row.SequenceNo != n || row.ValueAfter != 500*min(n, 20000-n) || row.QuantityAfter != 1000*min(n, 20000-n) {
						b.Fatal("unexpected stock balance")
					}
					if n > 10000 {
						if row.Kind != "REVERSAL" || row.SourceKind != "PURCHASE" || row.SourceQuantityAfter != row.QuantityBefore || row.SourceValueBefore != row.ValueAfter {
							b.Fatal("correction lookup lost its exact source")
						}
					} else if row.Kind != "PURCHASE" || row.SourceKind != "" || row.OriginalID != "" {
						b.Fatal("unexpected original")
					}
				}
			}
		})
	}
}
