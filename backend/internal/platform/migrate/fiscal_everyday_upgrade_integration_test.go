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
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// B-BR-FIS-130..149. Upgrade a populated journal one migration at a time.
// Each one first fails at its last statement, must leave no trace, and then
// applies. The insert statement of the previous release keeps working.
func TestFiscalEverydayUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const first = "000630_fiscal_purchase_correction.sql"
	chain := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file >= first {
			break
		}
		raw, err := fs.ReadFile(dbmigrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		chain[file] = &fstest.MapFile{Data: raw}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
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
	const org = "00000000-0000-4000-8000-000000000630"
	id := func(n byte) string {
		return "00000000-0000-4000-8000-0000000006" + string("0123456789abcdef"[n/16]) + string("0123456789abcdef"[n%16])
	}
	member, buy, sale := id(1), id(2), id(3)
	run("SELECT set_config('anpfuel.org_id',$1,false)", org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES($1,true,'Synthetic','America/Cuiaba','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-fiscal-everyday','active')`, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state,account_id) VALUES($1,$2,$2,'EXISTING_ACCOUNT','INVITED',$2)`, org, member)
	for n := byte(2); n < 40; n++ {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.ledger','fiscal',$2,repeat('a',64))`, org, id(n), member)
	}
	const entry = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,recorded_at,reporting_day,reporting_zone,
		sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment)
		VALUES ($1,$2,$3,'FILTER','UN','2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',`
	run(entry+`1,'PURCHASE',0,0,2000,1000,0,0,0,0)`, org, buy, member)
	run(entry+`2,'SALE',2000,1000,1000,500,900,500,0,0)`, org, sale, member)
	const cash = `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,amount_centavos,
		reference_digest,recorded_at,reporting_day,reporting_zone) VALUES ($1,$2,$3,$4,$5,'SETTLE','PIX','OUT',400,repeat($6,64),'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba')`
	run(cash, org, id(20), buy, member, 1, "a")
	const draft = `INSERT INTO org_fiscal_drafts(org_id,operation_id,actor_membership_id,sale_id,model,recorded_at,reporting_day,reporting_zone)
		VALUES ($1,$2,$3,$4,$5,'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba')`
	run(draft, org, id(30), member, sale, "55")
	var before string
	const legacy = `SELECT jsonb_agg(jsonb_build_array(operation_id,kind,sku,sequence_no,value_after,revenue,cost,reporting_day,recorded_at) ORDER BY operation_id)::text
		FROM org_fiscal_entries WHERE operation_id IN ($1,$2)`
	if err := conn.QueryRow(ctx, legacy, buy, sale).Scan(&before); err != nil {
		t.Fatal(err)
	}
	upgrade := func(file string, trace string) {
		t.Helper()
		body, err := fs.ReadFile(dbmigrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		chain[file] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
		var pg *pgconn.PgError
		if _, err := Apply(ctx, dsn, chain); !errors.As(err, &pg) || pg.Code != "22012" {
			t.Fatal("expected the forced failure", file, err)
		}
		present := func(want bool) {
			t.Helper()
			var found bool
			if err := conn.QueryRow(ctx, trace).Scan(&found); err != nil || found != want {
				t.Fatal("upgrade state", file, found, err)
			}
		}
		present(false)
		chain[file] = &fstest.MapFile{Data: body}
		if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != 1 {
			t.Fatal("retry", file, ids, err)
		}
		present(true)
		var after string
		if err := conn.QueryRow(ctx, legacy, buy, sale).Scan(&after); err != nil || after != before {
			t.Fatal("journal changed", file, err)
		}
	}
	column := func(table, name string) string {
		return `SELECT EXISTS(SELECT FROM pg_attribute WHERE attrelid='` + table + `'::regclass AND attname='` + name + `' AND NOT attisdropped)`
	}

	upgrade(first, column("org_fiscal_entries", "corrects_id"))
	run(entry+`3,'PURCHASE',1000,500,2000,1100,0,0,0,0)`, org, id(4), member) // Previous release.
	const correction = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,recorded_at,reporting_day,reporting_zone,
		sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,corrects_id,acquired_quantity,acquired_value)
		VALUES ($1,$2,$3,'FILTER','UN','2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',`
	refuse("23514", entry+`4,'CORRECTION',2000,1100,2000,1050,0,0,0,50)`, org, id(5), member)
	refuse("23514", correction+`4,'CORRECTION',2000,1100,2000,1050,0,0,0,50,$4,NULL,900)`, org, id(5), member, buy)
	refuse("23514", correction+`4,'CORRECTION',2000,1100,2000,1050,0,0,0,50,$4,0,900)`, org, id(5), member, buy)
	refuse("23514", correction+`4,'CORRECTION',2000,1100,2000,1050,1,0,0,50,$4,2000,900)`, org, id(5), member, buy)
	refuse("23514", correction+`4,'COUNT',2000,1100,2000,1050,0,0,0,-50,$4,2000,900)`, org, id(5), member, buy)
	refuse("23503", correction+`4,'CORRECTION',2000,1100,2000,1050,0,0,0,50,$4,2000,900)`, org, id(5), member, id(60))
	run(correction+`4,'CORRECTION',2000,1100,2000,1050,0,0,0,50,$4,2000,900)`, org, id(5), member, buy)
	run(correction+`5,'CORRECTION',2000,1050,2000,1000,0,0,0,50,$4,2000,800)`, org, id(6), member, buy)

	upgrade("000631_fiscal_draft_replacement.sql", column("org_fiscal_drafts", "replaces_id"))
	refuse("23505", draft, org, id(31), member, sale, "65") // Previous release.
	const replacement = `INSERT INTO org_fiscal_drafts(org_id,operation_id,actor_membership_id,sale_id,model,recorded_at,reporting_day,reporting_zone,replaces_id)
		VALUES ($1,$2,$3,$4,$5,'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',$6)`
	refuse("23503", replacement, org, id(31), member, buy, "65", id(30))
	refuse("23514", replacement, org, id(31), member, sale, "NFSE", id(30))
	refuse("23514", replacement, org, id(31), member, sale, "65", id(31))
	run(replacement, org, id(31), member, sale, "65", id(30))
	refuse("23505", replacement, org, id(32), member, sale, "65", id(30))
	run(replacement, org, id(32), member, sale, "55", id(31))

	upgrade("000632_fiscal_bank_transactions.sql", column("org_fiscal_cash", "statement_centavos"))
	refuse("23505", cash, org, id(21), buy, member, 2, "a") // Previous release never reuses a reference.
	run(cash, org, id(21), buy, member, 2, "b")
	const part = `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,amount_centavos,
		reference_digest,recorded_at,reporting_day,reporting_zone,statement_centavos,allocated_centavos,reference_use)
		VALUES ($1,$2,$3,$4,3,'SETTLE','PIX','OUT',400,repeat('a',64),'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',$5,$6,$7)`
	refuse("23505", part, org, id(22), buy, member, 400, 400, 1)
	refuse("23514", part, org, id(22), buy, member, 700, 800, 2)
	refuse("23514", part, org, id(22), buy, member, 700, 300, 2)
	refuse("23514", part, org, id(22), buy, member, 700, nil, 2)
	refuse("23514", part, org, id(22), buy, member, nil, 400, 2)
	refuse("23514", part, org, id(22), buy, member, 700, 700, 0)
	run(part, org, id(22), buy, member, 700, 700, 2)

	upgrade("000633_fiscal_openings.sql", column("org_fiscal_entries", "opening"))
	const opening = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,recorded_at,reporting_day,reporting_zone,
		quantity_before,value_before,cost,expense,adjustment,sku,unit,sequence_no,kind,original_id,quantity_after,value_after,revenue,opening)
		VALUES ($1,$2,$3,'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',0,0,0,0,0,`
	refuse("23514", opening+`'','',1,'OPENING_CASH',NULL,0,0,0,0)`, org, id(23), member)
	refuse("23514", opening+`'','',1,'OPENING_PAYABLE',NULL,0,0,5,5)`, org, id(23), member)
	refuse("23514", opening+`'ITEM','UN',1,'OPENING_PAYABLE',NULL,0,0,0,5)`, org, id(23), member)
	refuse("23514", opening+`'','',1,'OPENING',NULL,0,0,0,0)`, org, id(23), member)
	refuse("23514", opening+`'ITEM','UN',1,'OPENING',NULL,5,5,0,5)`, org, id(23), member)
	refuse("23514", opening+`'ITEM','UN',1,'OPENING',NULL,5,5,5,0)`, org, id(23), member)
	refuse("23514", opening+`'','',1,'SERVICE',NULL,0,0,5,5)`, org, id(23), member)
	refuse("23514", opening+`'','UN',1,'SERVICE',NULL,0,0,5,0)`, org, id(23), member)
	refuse("23514", opening+`'ITEM','UN',1,'PURCHASE',NULL,0,5,0,0)`, org, id(23), member) // Migration 600 checks remain.
	refuse("23514", opening+`'','',1,'REVERSAL',NULL,0,0,0,-5)`, org, id(23), member)
	run(opening+`'','',1,'OPENING_CASH',NULL,0,0,0,5)`, org, id(23), member)
	refuse("23514", opening+`'','',2,'REVERSAL',$2,0,0,0,-5)`, org, id(24), member)
	refuse("23514", opening+`'','',2,'REVERSAL','`+id(23)+`',0,0,0,5)`, org, id(24), member)
	run(opening+`'','',2,'REVERSAL','`+id(23)+`',0,0,0,-5)`, org, id(24), member)
	run(opening+`'ITEM','UN',1,'OPENING',NULL,5,5,0,0)`, org, id(25), member)

	upgrade("000634_fiscal_occurrence_day.sql", column("org_fiscal_cash", "occurred_on"))
	const dated = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,original_id,
		quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_zone,reporting_day,occurred_on)
		VALUES ($1,$2,$3,'','',$4,'EXPENSE',NULL,0,0,0,0,0,0,5,0,'2026-02-01T03:30:00Z','America/Cuiaba',$5::text::date,$6::text::date)`
	refuse("23514", dated, org, id(26), member, 3, "2026-02-01", nil)
	refuse("23514", dated, org, id(26), member, 3, "2026-02-01", "2026-02-01") // Still 31 January in the company.
	refuse("23514", dated, org, id(26), member, 3, "2026-01-31", "2026-01-30")
	refuse("23514", dated, org, id(26), member, 3, "1999-12-31", "1999-12-31")
	run(dated, org, id(26), member, 3, "2025-12-31", "2025-12-31")
	run(dated, org, id(27), member, 4, "2026-01-31", nil) // Previous release.
	const move = `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,original_id,method,direction,amount_centavos,
		reference_digest,recorded_at,reporting_zone,reporting_day,occurred_on)
		VALUES ($1,$2,$3,$4,$5,$6,$7::text::uuid,'PIX','OUT',5,$8,'2026-02-01T03:30:00Z','America/Cuiaba',$9::text::date,$10::text::date)`
	digest := strings.Repeat("c", 64)
	refuse("23514", move, org, id(28), id(26), member, 1, "SETTLE", nil, digest, "2026-02-01", nil)
	refuse("23514", move, org, id(28), id(26), member, 1, "SETTLE", nil, digest, "2026-02-01", "2026-02-01")
	refuse("23514", move, org, id(28), id(26), member, 1, "SETTLE", nil, "", "2026-01-31", nil) // Migration 603 checks remain.
	run(move, org, id(28), id(26), member, 1, "SETTLE", nil, digest, "2026-01-02", "2026-01-02")
	refuse("23514", move, org, id(29), id(26), member, 2, "MATCH", id(28), "", "2026-01-02", "2026-01-02")
	run(move, org, id(29), id(26), member, 2, "MATCH", id(28), "", "2026-01-31", nil)

	// B-BR-FIS-275..282. Use the same populated journal and force each
	// migration to roll back before retrying it.
	for _, file := range files {
		if file >= "000692" {
			break
		}
		if _, exists := chain[file]; !exists {
			data, err := fs.ReadFile(dbmigrations.Files, file)
			if err != nil {
				t.Fatal(err)
			}
			chain[file] = &fstest.MapFile{Data: data}
		}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	upgrade("000692_fiscal_settlements.sql", column("org_fiscal_cash", "principal_centavos"))
	upgrade("000693_fiscal_cash_compensation.sql", "SELECT to_regprocedure('org_fiscal_cash_compensation()') IS NOT NULL")
	// A legacy settlement keeps its bank amount as its principal. The
	// previous write statement still works with the new schema.
	run(cash, org, id(39), buy, member, 4, "f")
	var old bool
	if err := conn.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(principal_centavos IS NULL AND amount_centavos=400
	 AND interest_centavos=0 AND discount_centavos=0 AND fee_centavos=0 AND write_off_reason='')
	 FROM org_fiscal_cash WHERE org_id=$1 AND operation_id IN ($2,$3)`, org, id(20), id(39)).Scan(&old); err != nil || !old {
		t.Fatal("legacy settlement", err)
	}

	const fact = `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,
	  kind,original_id,method,direction,amount_centavos,reference_digest,principal_centavos,
	  interest_centavos,discount_centavos,fee_centavos,write_off_reason,recorded_at,reporting_day,reporting_zone)
	 VALUES($1,$2,$3,$4,$5,$6,$7::text::uuid,$8,$9,$10,$11,$12,$13,$14,$15,$16,'2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba')`
	ref := strings.Repeat("d", 64)
	refuse("23514", fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 440, ref, 400, 50, 20, 10, "")
	refuse("23514", fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 420, ref, nil, 50, 20, 10, "")
	refuse("23514", fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 0, ref, 400, 0, 400, 0, "")
	refuse("23514", fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 100, ref, 400, 200, 500, 0, "")
	refuse("23514", fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 420, ref, 400, 20, 10, -10, "")
	run(fact, org, id(35), sale, member, 1, "SETTLE", nil, "PIX", "IN", 420, ref, 400, 50, 20, 10, "")
	// A reversal cannot change the original split even if the bank amount agrees.
	refuse("23514", fact, org, id(36), sale, member, 2, "REVERSE", id(35), "PIX", "OUT", 420, "", 410, 40, 20, 10, "")
	refuse("23514", fact, org, id(36), sale, member, 2, "REVERSE", id(35), "PIX", "OUT", 420, "", nil, 0, 0, 0, "")
	run(fact, org, id(36), sale, member, 2, "REVERSE", id(35), "PIX", "OUT", 420, "", 400, 50, 20, 10, "")
	refuse("23514", fact, org, id(37), sale, member, 3, "WRITE_OFF", nil, "OTHER", "IN", 0, "", 900, 0, 0, 0, "FORGIVEN")
	refuse("23514", fact, org, id(37), sale, member, 3, "WRITE_OFF", nil, "OTHER", "IN", 1, "", 900, 0, 0, 0, "UNCOLLECTIBLE")
	refuse("23514", fact, org, id(37), sale, member, 3, "WRITE_OFF", nil, "OTHER", "IN", 0, ref, 900, 0, 0, 0, "UNCOLLECTIBLE")
	refuse("23514", fact, org, id(37), sale, member, 3, "WRITE_OFF", nil, "OTHER", "IN", 0, "", 900, 1, 0, 0, "UNCOLLECTIBLE")
	run(fact, org, id(37), sale, member, 3, "WRITE_OFF", nil, "OTHER", "IN", 0, "", 900, 0, 0, 0, "UNCOLLECTIBLE")
	refuse("23514", fact, org, id(38), sale, member, 4, "MATCH", id(37), "OTHER", "IN", 900, "", nil, 0, 0, 0, "")
	refuse("23514", fact, org, id(38), sale, member, 4, "WRITE_OFF", nil, "OTHER", "IN", 0, "", 900, 0, 0, 0, "UNCOLLECTIBLE")
	refuse("23514", fact, org, id(38), sale, member, 4, "REVERSE", id(37), "OTHER", "OUT", 0, "", 899, 0, 0, 0, "UNCOLLECTIBLE")
	run(fact, org, id(38), sale, member, 4, "REVERSE", id(37), "OTHER", "OUT", 0, "", 900, 0, 0, 0, "UNCOLLECTIBLE")

	upgrade("000694_fiscal_quantity_returns.sql", "SELECT EXISTS(SELECT FROM pg_constraint WHERE conname='org_fiscal_entries_return_balance')")
	upgrade("000695_fiscal_return_balance.sql", "SELECT to_regprocedure('org_fiscal_return_balance()') IS NOT NULL")
	const returned = "6,'CUSTOMER_RETURN',2000,1000,2500,1250,-450,-250,0,0,$4,"
	refuse("23514", correction+returned+"500,450)", org, id(33), member, buy)
	refuse("23514", correction+returned+"499,450)", org, id(33), member, sale)
	refuse("23514", correction+returned+"500,451)", org, id(33), member, sale)
	run(correction+returned+"500,450)", org, id(33), member, sale)
	refuse("23514", correction+"7,'CUSTOMER_RETURN',2500,1250,3000,1500,-450,-250,0,0,$4,500,450)", org, id(34), member, sale)
	run(correction+"7,'CUSTOMER_RETURN',2500,1250,3000,1500,-450,-250,0,0,$4,0,0)", org, id(34), member, sale)

	upgrade("000696_fiscal_commercial.sql", "SELECT to_regclass('org_fiscal_orders') IS NOT NULL")
	upgrade("000697_fiscal_commercial_integrity.sql", "SELECT to_regprocedure('org_fiscal_check_order()') IS NOT NULL")
	// A header cannot commit without the linked postings and payments.
	refuse("23514", `INSERT INTO org_fiscal_orders(org_id,order_id,establishment_id,draft_id,external_number,model,
      discount_centavos,freight_centavos,total_centavos,line_count,payment_count)
      VALUES($1,$2,'00000000-0000-0000-0000-000000000000',$3,'1','55',0,0,900,1,1)`, org, sale, id(30))

	upgrade("000698_fiscal_order_principal.sql", "SELECT to_regprocedure('org_fiscal_order_principal()') IS NOT NULL")
	// The January components above were fully reversed inside January.
	// Keep that period visible with zero income and expense.
	jan := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	monthly, err := fiscal.New(conn).FiscalCashFlows(ctx, fiscal.FiscalCashFlowsParams{OrgID: org, Every: true, EstablishmentID: "00000000-0000-0000-0000-000000000000",
		MonthStart: pgtype.Date{Time: jan, Valid: true}, AsOf: pgtype.Timestamptz{Time: jan.AddDate(0, 1, 1), Valid: true}})
	if err != nil || !monthly.HasComponents || monthly.FinancialIncome != "0" || monthly.FinancialExpense != "0" {
		t.Fatal("fully reversed components", monthly, err)
	}

	// An immediate sale must settle its entire principal. Here the bank
	// amount agrees with the document, but 20 of 900 is interest.
	run(entry+`8,'SALE',3000,1500,2000,1000,900,500,0,0)`, org, id(11), member)
	run(draft, org, id(12), member, id(11), "55")
	run(fact, org, id(13), id(11), member, 1, "SETTLE", nil, "PIX", "IN", 900, strings.Repeat("1", 64), 880, 20, 0, 0, "")
	refuse("23514", `WITH header AS (
      INSERT INTO org_fiscal_orders(org_id,order_id,establishment_id,draft_id,external_number,model,
        discount_centavos,freight_centavos,total_centavos,line_count,payment_count)
      VALUES($1,$2,'00000000-0000-0000-0000-000000000000',$3,'1','55',0,0,900,1,1)
      RETURNING org_id,order_id
    ), lines AS (
      INSERT INTO org_fiscal_order_lines(org_id,order_id,line_no,sale_id,gross_centavos,discount_centavos,freight_centavos)
      SELECT org_id,order_id,1,order_id,900,0,0 FROM header RETURNING org_id,order_id
    )
    INSERT INTO org_fiscal_order_payments(org_id,order_id,payment_no,cash_id,method,amount_centavos)
    SELECT org_id,order_id,1,$4,'PIX',900 FROM lines`, org, id(11), id(12), id(13))

	refuse("23514", fact, org, id(7), id(27), member, 1, "SETTLE", nil, "PIX", "OUT", 5, strings.Repeat("e", 64), 5, 2, 1, 1, "")
	checkFiscalPayableComponents(t, ctx, fiscal.New(conn), org, member, id)
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal("later migrations", err)
	}
}

// A legacy five-centavo expense goes through four different months.
// Bank flows and finance charges follow the posting month. Principal
// alone clears the payable, including on a noncash write-off.
func checkFiscalPayableComponents(t *testing.T, ctx context.Context, q *fiscal.Queries, org, member string, id func(byte) string) {
	t.Helper()
	base := fiscal.FiscalCashRecordParams{OrgID: org, Member: member, EntryID: id(27), PrincipalCentavos: 5, ReferenceUse: 1, ReportingZone: "America/Cuiaba"}
	paid := base
	paid.Kind, paid.Direction, paid.Method = "SETTLE", "OUT", "PIX"
	paid.AmountCentavos, paid.StatementCentavos, paid.AllocatedCentavos = 7, 7, 7
	paid.InterestCentavos, paid.DiscountCentavos, paid.FeeCentavos = 2, 1, 1
	paid.ReferenceDigest = strings.Repeat("e", 64)
	undo := paid
	undo.Kind, undo.Direction, undo.OriginalID = "REVERSE", "IN", id(7)
	undo.ReferenceDigest, undo.StatementCentavos, undo.AllocatedCentavos = "", 0, 0
	off := base
	off.Kind, off.Direction, off.Method, off.WriteOffReason = "WRITE_OFF", "OUT", "OTHER", "FORGIVEN"
	restore := off
	restore.Kind, restore.Direction, restore.OriginalID = "REVERSE", "IN", id(9)
	const all = "00000000-0000-0000-0000-000000000000"
	for i, tc := range []struct {
		event                         fiscal.FiscalCashRecordParams
		in, out, net, income, expense string
		principal, unmatched, active  int64
	}{
		{paid, "0", "7", "-7", "1", "3", 5, 1, 0},
		{undo, "7", "0", "7", "-1", "-3", 0, 0, 0},
		{off, "0", "0", "0", "5", "0", 5, 0, 1},
		{restore, "0", "0", "0", "-5", "0", 0, 0, 0},
	} {
		day := time.Date(2026, time.February+time.Month(i), 1, 12, 0, 0, 0, time.UTC)
		at := pgtype.Timestamptz{Time: day, Valid: true}
		e := tc.event
		e.OperationID, e.SourceRevision, e.RecordedAt, e.ReportingDay = id(byte(7+i)), int64(i+1), at, day.Format(time.DateOnly)
		if err := q.FiscalCashRecord(ctx, e); err != nil {
			t.Fatal("cash record", i, err)
		}
		active, err := q.FiscalHasWriteOff(ctx, fiscal.FiscalHasWriteOffParams{OrgID: org, EntryID: e.EntryID})
		if err != nil || active != (tc.active == 1) {
			t.Fatal("write-off lock", i, active, err)
		}
		got, err := q.FiscalCashFlows(ctx, fiscal.FiscalCashFlowsParams{OrgID: org, AsOf: at, MonthStart: pgtype.Date{Time: day, Valid: true}, Every: true, EstablishmentID: all})
		want := fiscal.FiscalCashFlowsRow{Inflow: tc.in, Outflow: tc.out, Net: tc.net, FinancialIncome: tc.income, FinancialExpense: tc.expense, HasComponents: true}
		if err != nil || got != want {
			t.Fatal("monthly components", i, got, want, err)
		}
		a, err := q.FiscalCashAccounts(ctx, fiscal.FiscalCashAccountsParams{OrgID: org, AsOf: at, EntryIds: []string{e.EntryID}, Every: true, EstablishmentID: all, BeforeAt: at, BeforeID: all})
		if err != nil || len(a) != 1 || a[0].Paid != tc.principal || a[0].Unmatched != tc.unmatched || a[0].ActiveWriteOffs != tc.active {
			t.Fatal("principal cleared", i, a, err)
		}
	}
}
