//go:build integration

package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Exercise the real migration ledger on populated tables, then use the
// generated release grants on a new, unprivileged role. No triggers are disabled.
func TestFiscalUpgradeRecoveryAndRuntimeIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const workspace = "000600_fiscal_workspace.sql"
	const billing = "000601_fiscal_billing.sql"
	chain := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file >= workspace {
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
			t.Fatal(err)
		}
	}
	assertTrue := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := conn.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("expected true for %s, got %v (%v)", sql, ok, err)
		}
	}
	wantState := func(err error, code string) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code {
			t.Fatalf("expected SQLSTATE %s, got %v", code, err)
		}
	}
	upgradeWithRecovery := func(file string, afterFailure func(), tables ...string) {
		t.Helper()
		body, err := fs.ReadFile(dbmigrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		// Reach the end of the DDL, then force the transaction to abort.
		chain[file] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
		_, err = Apply(ctx, dsn, chain)
		wantState(err, "22012")
		assertTrue("SELECT NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)", file[:6])
		for _, table := range tables {
			assertTrue("SELECT to_regclass($1) IS NULL", table)
		}
		if afterFailure != nil {
			afterFailure()
		}
		chain[file] = &fstest.MapFile{Data: body}
		if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != 1 || ids[0] != file[:6] {
			t.Fatalf("retry %s: %v %v", file, ids, err)
		}
		if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != 0 {
			t.Fatalf("replay %s: %v %v", file, ids, err)
		}
		for _, table := range tables {
			assertTrue("SELECT to_regclass($1) IS NOT NULL", table)
		}
	}
	upgrade := func(file string, tables ...string) {
		t.Helper()
		upgradeWithRecovery(file, nil, tables...)
	}

	const org = "00000000-0000-4000-8000-000000000523"
	const other = "00000000-0000-4000-8000-000000000524"
	const member = "00000000-0000-4000-8000-000000000101"
	const buy = "00000000-0000-4000-8000-000000000102"
	const sale = "00000000-0000-4000-8000-000000000103"
	const draft = "00000000-0000-4000-8000-000000000104"
	const checkout = "00000000-0000-4000-8000-000000000105"
	const receipt = "00000000-0000-4000-8000-000000000106"
	const plan = "00000000-0000-4000-8000-000000000108"
	const evidence = "00000000-0000-4000-8000-000000000107"
	scope := func(id string) { run("SELECT set_config('anpfuel.org_id',$1,false)", id) }
	scope(org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES($1,true,'Synthetic','UTC','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-fiscal-owner','active')`, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state,account_id)
		VALUES($1,$2,$2,'EXISTING_ACCOUNT','INVITED',$2)`, org, member)
	for _, id := range []string{buy, sale, draft, checkout} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.ledger','fiscal',$2,repeat('a',64))`, org, id, member)
	}

	upgrade(workspace, "org_fiscal_entries", "org_fiscal_drafts")
	assertTrue(`SELECT count(*)=2 FROM pg_class WHERE oid IN ('org_fiscal_entries'::regclass,
		'org_fiscal_drafts'::regclass) AND relrowsecurity AND relforcerowsecurity`)
	const entry = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,
		recorded_at,reporting_day,reporting_zone,sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment)
		VALUES ($1,$2,$3,'FILTER','UN','2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',`
	run(entry+`1,'PURCHASE',0,0,2000,1000,0,0,0,0)`, org, buy, member)

	upgrade(billing, "fiscal_checkouts", "fiscal_stripe_events")
	upgrade("000602_fiscal_access_indexes.sql", "fiscal_session_events", "org_fiscal_item_sequence", "org_fiscal_entry_day", "org_fiscal_draft_day")
	upgrade("000603_fiscal_cash.sql", "org_fiscal_cash", "org_fiscal_cash_reference", "org_fiscal_cash_followup", "org_fiscal_cash_day", "org_fiscal_cash_recent", "org_fiscal_cash_month")
	upgrade("000604_fiscal_clients.sql", "org_fiscal_clients", "org_fiscal_client_revocations", "org_fiscal_usage", "org_fiscal_requests", "org_fiscal_attempts")
	upgrade("000605_fiscal_schedules.sql", "org_fiscal_schedules", "org_fiscal_schedule_recent", "org_fiscal_schedule_version")
	upgrade("000606_fiscal_replay_index.sql", "org_fiscal_replay_operation")
	assertTrue(`SELECT count(*)=5 FROM pg_class WHERE oid IN ('org_fiscal_attempts'::regclass,'org_fiscal_clients'::regclass,'org_fiscal_client_revocations'::regclass,
		'org_fiscal_usage'::regclass,'org_fiscal_requests'::regclass) AND relrowsecurity AND relforcerowsecurity`)
	assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_fiscal_cash'::regclass`)
	assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='fiscal_checkouts'::regclass`)
	assertTrue(`SELECT NOT EXISTS (SELECT FROM fiscal_checkouts)
		AND NOT EXISTS (SELECT FROM fiscal_stripe_events)
		AND (SELECT count(*) FROM org_audit_events WHERE org_id=$1)=4
		AND (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$2 AND value_after=1000)=1`, org, buy)

	// Upgrade a populated prior checkout. Unbound legacy records cannot
	// acquire new links or block the global uniqueness constraints.
	run(`INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce)
        VALUES ($1,$2,$3,'STARTER',repeat('d',64),decode(repeat('1',64),'hex'))`, org, buy, member)
	upgrade("000607_fiscal_link_reservations.sql", "fiscal_unique_link", "fiscal_unique_url", "fiscal_signed_link")
	assertTrue(`SELECT link_digest='' AND link_url_digest='' AND reference_digest=repeat('d',64)
        FROM fiscal_checkouts WHERE org_id=$1 AND operation_id=$2`, org, buy)
	run("DELETE FROM fiscal_checkouts WHERE org_id=$1 AND operation_id=$2", org, buy)
	upgrade("000608_fiscal_products.sql", "org_fiscal_products")
	assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_fiscal_products'::regclass`)
	assertTrue(`SELECT NOT EXISTS (SELECT FROM org_fiscal_products)
		AND (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1 AND sku='FILTER' AND value_after=1000)=1`, org)
	assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_fiscal_schedules'::regclass`)
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 VALUES($1,$2,$3,'fiscal.schedule.recorded','fiscal.schedule',$2,repeat('b',64))`, org, plan, member)
	for _, id := range []string{receipt, evidence} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.cash.recorded','fiscal.cash',$2,repeat('b',64))`, org, id, member)
	}

	// B-BR-FIS-033. Upgrade a paid term with every pre-stock action.
	// Retain the original receipts throughout the runtime isolation checks.
	const legacyClient = "00000000-0000-4000-8000-000000000110"
	run(`INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)
 VALUES ($1,$2,$2,'OWNER','ORG',$1,clock_timestamp(),$2,'synthetic')`, org, member)
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 VALUES($1,$2,$3,'fiscal.client.granted','fiscal.client',$2,repeat('d',64))`, org, legacyClient, member)
	run(`INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at)
 VALUES($1,$2,$3,$3,$3,decode(repeat('d',64),'hex'),
 ARRAY['ledger.read','ledger.write','cash.read','cash.write','schedule.read','schedule.write'],
 statement_timestamp(),statement_timestamp()+interval '1 day')`, org, legacyClient, member)
	run(`INSERT INTO org_fiscal_usage(org_id,term_start,term_end,plan,used) VALUES ($1,1,10,'STARTER',10)`, org)
	const recordAction = `INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
 VALUES ($1,$2,gen_random_uuid(),1,$3,$4,$5)`
	writes := map[string]any{"entries/post": buy, "drafts/create": draft, "cash/record": receipt, "cash/schedule": plan}
	for _, action := range []string{"report/read", "overview/read", "entries/post", "drafts/create", "cash/read",
		"cash/history", "cash/record", "cash/terms", "cash/agenda", "cash/schedule"} {
		run(recordAction, org, legacyClient, action, writes[action], true)
	}
	const legacyRows = `SELECT jsonb_agg(to_jsonb(r) ORDER BY request_id)::text FROM org_fiscal_requests r WHERE org_id=$1 AND term_start=1`
	var originalRows string
	if err := conn.QueryRow(ctx, legacyRows, org).Scan(&originalRows); err != nil {
		t.Fatal(err)
	}
	checkOldAction := func() {
		t.Helper()
		assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
		_, err := conn.Exec(ctx, recordAction, org, legacyClient, "stock/history", nil, true)
		wantState(err, "23514")
	}
	checkOldAction()
	upgradeWithRecovery("000609_fiscal_stock_history.sql", checkOldAction)
	assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
	assertTrue(`SELECT convalidated FROM pg_constraint WHERE conrelid='org_fiscal_requests'::regclass
		AND conname='org_fiscal_requests_action_check'`)

	// B-BR-FIS-035. Reservation and recovery add empty, operator-only
	// tables. Neither the aborted upgrade nor its retry can rewrite history.
	dpsTables := []string{"org_fiscal_dps_series", "org_fiscal_dps_jobs", "org_fiscal_dps_steps"}
	const preDPS = `SELECT jsonb_build_array(
		(SELECT jsonb_agg(to_jsonb(e) ORDER BY operation_id) FROM org_fiscal_entries e WHERE org_id=$1),
		(SELECT jsonb_agg(to_jsonb(a) ORDER BY operation_id) FROM org_audit_events a WHERE org_id=$1),
		(SELECT jsonb_agg(to_jsonb(c) ORDER BY client_id) FROM org_fiscal_clients c WHERE org_id=$1),
		(SELECT jsonb_agg(to_jsonb(u) ORDER BY term_start) FROM org_fiscal_usage u WHERE org_id=$1))::text`
	var priorState string
	if err := conn.QueryRow(ctx, preDPS, org).Scan(&priorState); err != nil {
		t.Fatal(err)
	}
	checkDPSUpgrade := func() {
		t.Helper()
		assertTrue("SELECT ("+preDPS+")=$2", org, priorState)
		assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
	}
	upgradeWithRecovery("000610_fiscal_dps_recovery.sql", checkDPSUpgrade, dpsTables...)
	checkDPSUpgrade()
	for _, table := range dpsTables {
		assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid=$1::text::regclass`, table)
		assertTrue("SELECT NOT EXISTS (SELECT FROM " + pgx.Identifier{table}.Sanitize() + ")")
	}

	// Keep the original paid count and receipts on a populated upgrade.
	// Historical free attempts cannot be reconstructed after expiration.
	upgradeWithRecovery("000611_fiscal_activity.sql", checkDPSUpgrade)
	assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
	assertTrue(`SELECT used=10 AND observed_from=0 AND replays=0 AND refusals=0
		AND quota_exceeded=0 AND rate_limited=0 FROM org_fiscal_usage WHERE org_id=$1 AND term_start=1`, org)

	// Reproduce the default privileges installed by an earlier runtime-role
	// release. Only the four new journal relations must lose these grants.
	role := fmt.Sprintf("fiscal_runtime_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{role}.Sanitize()
	run("CREATE ROLE " + quoted + " NOLOGIN NOSUPERUSER NOBYPASSRLS")
	defer func() {
		// The test ends as the owner of tables that later migrations reference.
		if _, err := conn.Exec(context.Background(), "RESET ROLE; DROP OWNED BY "+quoted+" CASCADE; DROP ROLE "+quoted); err != nil {
			t.Error(err)
		}
	}()
	run("ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO " + quoted)
	run("CREATE TABLE public.fiscal_acl_before (id integer)")
	const ordinaryDML = `SELECT bool_and(has_table_privilege($1::name,$2::text,p))
		FROM unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE']) AS priv(p)`
	const noJournalAccess = `SELECT NOT has_table_privilege($1::name,$2::text,
			'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER,MAINTAIN')
			AND NOT has_any_column_privilege($1::name,$2::text,'SELECT,INSERT,UPDATE,REFERENCES')`
	assertTrue(ordinaryDML, role, "public.fiscal_acl_before")

	// B-BR-FIS-039. Roll back the complete 612 DDL on a populated 611
	// schema. Retain its paid term, activity counters and exact receipts.
	nfeTables := []string{"org_fiscal_nfe_issuers", "org_fiscal_nfe_series", "org_fiscal_nfe_jobs", "org_fiscal_nfe_steps"}
	run("UPDATE org_fiscal_usage SET observed_from=1, replays=2, refusals=3, quota_exceeded=1, rate_limited=1 WHERE term_start=1")
	if err := conn.QueryRow(ctx, preDPS, org).Scan(&priorState); err != nil {
		t.Fatal(err)
	}
	upgradeWithRecovery("000612_fiscal_nfe_recovery.sql", func() {
		checkDPSUpgrade()
		assertTrue(ordinaryDML, role, "public.fiscal_acl_before")
	}, nfeTables...)
	checkDPSUpgrade()
	run("CREATE TABLE public.fiscal_acl_after (id integer)")
	assertTrue(ordinaryDML, role, "public.fiscal_acl_before")
	assertTrue(ordinaryDML, role, "public.fiscal_acl_after")
	for _, table := range nfeTables {
		assertTrue(noJournalAccess, role, table)
		assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid=$1::text::regclass`, table)
		assertTrue("SELECT NOT EXISTS (SELECT FROM " + pgx.Identifier{table}.Sanitize() + ")")
		assertTrue(`SELECT count(*)=2 AND bool_or(polcmd='r') AND bool_or(polcmd='a')
			FROM pg_policy WHERE polrelid=$1::text::regclass`, table)
	}

	// B-BR-FIS-042. Keep the previous release's default DML in force
	// during the upgrade. Neither journal may bootstrap its own permits.
	const permitTable = "fiscal_journal_permits"
	const journalOrg = "00000000-0000-4000-8000-000000000536"
	journalTables := append(dpsTables, nfeTables...)
	seedFiscalJournalUpgrade(t, ctx, conn, journalOrg, member)
	scope(journalOrg)
	previousRows := make(map[string]string)
	for _, table := range journalTables {
		sql := "SELECT jsonb_agg(to_jsonb(j) ORDER BY to_jsonb(j))::text FROM " + pgx.Identifier{table}.Sanitize() + " j WHERE org_id=$1"
		var record string
		if err := conn.QueryRow(ctx, sql, journalOrg).Scan(&record); err != nil || record == "" {
			t.Fatal("missing pre-upgrade journal", table, err)
		}
		previousRows[sql] = record
	}
	scope(org)
	checkJournals := func(restricted bool) {
		t.Helper()
		checkDPSUpgrade()
		assertTrue(ordinaryDML, role, "public.fiscal_acl_before")
		assertTrue(ordinaryDML, role, "public.fiscal_acl_after")
		scope(journalOrg)
		for sql, record := range previousRows {
			assertTrue("SELECT ("+sql+")=$2", journalOrg, record)
		}
		for _, table := range journalTables {
			assertTrue(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid=$1::text::regclass`, table)
			assertTrue(`SELECT count(*)=2 AND bool_or(polcmd='r') AND bool_or(polcmd='a')
				FROM pg_policy WHERE polrelid=$1::text::regclass AND polpermissive`, table)
			assertTrue(`SELECT CASE WHEN $2::boolean THEN count(*)=2 AND bool_or(polcmd='r') AND bool_or(polcmd='a')
				ELSE count(*)=0 END FROM pg_policy WHERE polrelid=$1::text::regclass AND NOT polpermissive`, table, restricted)
		}
		scope(org)
	}
	upgradeWithRecovery("000613_fiscal_journal_permits.sql", func() { checkJournals(false) }, permitTable)
	checkJournals(true)
	assertTrue(`SELECT relkind='r' AND relpersistence='u' AND relrowsecurity AND NOT relforcerowsecurity
		AND relowner=current_user::regrole FROM pg_class WHERE oid='public.fiscal_journal_permits'::regclass`)
	assertTrue(`SELECT NOT EXISTS (SELECT FROM public.fiscal_journal_permits)`)
	assertTrue(`SELECT NOT EXISTS (SELECT FROM pg_class c CROSS JOIN LATERAL aclexplode(c.relacl) a
		WHERE c.oid='public.fiscal_journal_permits'::regclass AND a.grantee<>c.relowner)
		AND NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='public.fiscal_journal_permits'::regclass AND attacl IS NOT NULL)`)
	assertTrue(noJournalAccess, role, permitTable)
	run("CREATE TABLE public.fiscal_acl_after_permits (id integer)")
	assertTrue(ordinaryDML, role, "public.fiscal_acl_after_permits")
	run("DROP TABLE public.fiscal_acl_after_permits")
	run("ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM " + quoted)
	run("DROP TABLE public.fiscal_acl_before, public.fiscal_acl_after")
	run("UPDATE org_fiscal_usage SET observed_from=0, replays=0, refusals=0, quota_exceeded=0, rate_limited=0 WHERE term_start=1")

	// B-BR-FIS-043. A failed upgrade must preserve paid request receipts,
	// the original action constraints and the pre-existing cash indexes.
	checkPreMovements := func() {
		t.Helper()
		assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
		assertTrue("SELECT to_regclass('org_fiscal_cash_movements') IS NULL AND to_regclass('org_fiscal_cash_day') IS NOT NULL")
		_, err := conn.Exec(ctx, recordAction, org, legacyClient, "cash/movements", nil, true)
		wantState(err, "23514")
	}
	checkPreMovements()
	upgradeWithRecovery("000614_fiscal_cash_movements.sql", checkPreMovements, "org_fiscal_cash_movements")
	assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
	assertTrue(`SELECT convalidated FROM pg_constraint WHERE conrelid='org_fiscal_requests'::regclass
		AND conname='org_fiscal_requests_action_check'`)

	// B-BR-FIS-044. A rollback must restore the prior action vocabulary.
	// Stock reads have no write identifier and can never be free replays.
	checkPreLookup := func() {
		t.Helper()
		assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
		_, err := conn.Exec(ctx, recordAction, org, legacyClient, "stock/read", nil, true)
		wantState(err, "23514")
		run("BEGIN")
		run(recordAction, org, legacyClient, "cash/movements", nil, true)
		run("ROLLBACK")
	}
	checkPreLookup()
	upgradeWithRecovery("000615_fiscal_stock_lookup.sql", checkPreLookup)
	assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
	assertTrue(`SELECT convalidated FROM pg_constraint WHERE conrelid='org_fiscal_requests'::regclass
        AND conname='org_fiscal_requests_action_check'`)

	// B-BR-FIS-045. Preserve an old writer's unclassified expense on
	// failure, retry and replay. Keep the later fixture independent.
	const insertExpense = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,
        recorded_at,reporting_day,reporting_zone,sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment)
        VALUES ($1,$2,$3,'','','2026-02-01T03:30:00Z','2026-01-31','America/Cuiaba',1,'EXPENSE',0,0,0,0,0,0,925,0)`
	run(insertExpense, org, checkout, member)
	checkPreCategory := func() {
		t.Helper()
		assertTrue("SELECT ("+legacyRows+")=$2", org, originalRows)
		assertTrue(`SELECT NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='org_fiscal_entries'::regclass
          AND attname='expense_category' AND NOT attisdropped)`)
		assertTrue("SELECT expense=925 FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$2", org, checkout)
	}
	checkPreCategory()
	upgradeWithRecovery("000616_fiscal_expense_category.sql", checkPreCategory)
	assertTrue("SELECT expense_category='' AND expense=925 FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$2", org, checkout)
	assertTrue(`SELECT convalidated FROM pg_constraint WHERE conrelid='org_fiscal_entries'::regclass
      AND conname='org_fiscal_entries_expense_category'`)
	for _, bad := range []string{"OTHER ", "UNCLASSIFIED", "STOCK_CONSUMPTION", "rent"} {
		_, err = conn.Exec(ctx, "UPDATE org_fiscal_entries SET expense_category=$1 WHERE org_id=$2 AND operation_id=$3", bad, org, checkout)
		wantState(err, "23514")
	}
	_, err = conn.Exec(ctx, "UPDATE org_fiscal_entries SET expense_category='RENT' WHERE org_id=$1 AND operation_id=$2", org, buy)
	wantState(err, "23514")
	checkCheckoutResolution(t, ctx, conn, org, other, member, quoted, upgradeWithRecovery)
	// Runtime grants always name the current head, including later migrations.
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	// The current report reads the current schema, so check it at the head.
	month := fiscal.FiscalReportParams{OrgID: org, EstablishmentID: site.Default, MonthStart: pgtype.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}, IncludeExpenses: true}
	legacy, err := fiscal.New(conn).FiscalReport(ctx, month)
	if err != nil || legacy.Expense != "925" || !strings.Contains(legacy.ExpenseBreakdown, "UNCLASSIFIED") {
		t.Fatal("lost legacy expense", legacy, err)
	}
	run("DELETE FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$2", org, checkout)
	if change, err := GrantRuntime(ctx, dsn, roles.RuntimeGrants, roles.ServedGrants, role); err != nil || !change.Applied {
		t.Fatalf("runtime grants: %v %v", change, err)
	}
	run("SET ROLE " + quoted)
	// A valid organization scope must never give the serving role access
	// to ciphertext or allow it to reserve numbers or advance a job.
	scope(org)
	for _, table := range append(journalTables, permitTable) {
		assertTrue(noJournalAccess, role, table)
		name := pgx.Identifier{table}.Sanitize()
		for _, sql := range []string{
			"SELECT * FROM " + name + " LIMIT 0",
			"INSERT INTO " + name + " DEFAULT VALUES",
			"UPDATE " + name + " SET org_id=DEFAULT WHERE false",
			"DELETE FROM " + name + " WHERE false",
		} {
			_, err := conn.Exec(ctx, sql)
			wantState(err, "42501")
		}
	}
	// The original table policies cover every activity counter.
	for _, wrong := range []string{"", other} {
		scope(wrong)
		tag, err := conn.Exec(ctx, "UPDATE org_fiscal_usage SET replays=1, observed_from=1 WHERE org_id=$1", org)
		if err != nil || tag.RowsAffected() != 0 {
			t.Fatal("foreign activity write", err)
		}
		assertTrue("SELECT NOT EXISTS(SELECT replays FROM org_fiscal_usage)")
	}
	scope(org)
	for _, set := range []string{
		"observed_from=10", "observed_from=-1", "refusals=1", "replays=1",
		"observed_from=1, replays=-1", "observed_from=1, refusals=-1",
		"observed_from=1, replays=9007199254740992", "observed_from=1, refusals=9007199254740992",
		"observed_from=1, quota_exceeded=-1", "observed_from=1, rate_limited=-1",
		"observed_from=1, refusals=1, quota_exceeded=1, rate_limited=1",
	} {
		_, err = conn.Exec(ctx, "UPDATE org_fiscal_usage SET "+set+" WHERE term_start=1")
		wantState(err, "23514")
	}
	run("BEGIN")
	run("UPDATE org_fiscal_usage SET observed_from=1, replays=1, refusals=3, quota_exceeded=1, rate_limited=1 WHERE term_start=1")
	run("ROLLBACK")
	assertTrue("SELECT used=10 AND observed_from=0 AND refusals=0 AND replays=0 FROM org_fiscal_usage WHERE term_start=1")
	// All three additions are charged reads, under the existing RLS policy.
	for _, action := range []string{"stock/history", "cash/movements", "stock/read"} {
		for _, wrong := range []string{"", other} {
			scope(wrong)
			_, err = conn.Exec(ctx, recordAction, org, legacyClient, action, nil, true)
			wantState(err, "42501")
		}
		scope(org)
		_, err = conn.Exec(ctx, recordAction, org, legacyClient, action, buy, true)
		wantState(err, "23514")
		_, err = conn.Exec(ctx, recordAction, org, legacyClient, action, nil, false)
		wantState(err, "23514")
	}
	_, err = conn.Exec(ctx, recordAction, org, legacyClient, "stock/list", nil, true)
	wantState(err, "23514")
	run("BEGIN")
	run("UPDATE org_fiscal_usage SET used=used+3 WHERE term_start=1")
	run(recordAction, org, legacyClient, "stock/read", nil, true)
	run(recordAction, org, legacyClient, "stock/history", nil, true)
	run(recordAction, org, legacyClient, "cash/movements", nil, true)
	run("COMMIT")
	assertTrue(`SELECT count(*)=13 AND count(DISTINCT action)=13 AND bool_and(charged)
		AND count(*) FILTER (WHERE action='stock/read' AND operation_id IS NULL)=1
		AND count(*) FILTER (WHERE action='cash/movements' AND operation_id IS NULL)=1
		AND count(*) FILTER (WHERE action='stock/history' AND operation_id IS NULL)=1
		FROM org_fiscal_requests WHERE term_start=1`)
	const product = "00000000-0000-4000-8000-000000000531"
	const correction = "00000000-0000-4000-8000-000000000532"
	for _, id := range []string{product, correction} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 VALUES($1,$2,$3,'fiscal.product.declared','fiscal.product',$2,repeat('f',64))`, org, id, member)
	}
	const declareProduct = `INSERT INTO org_fiscal_products(org_id,operation_id,actor_membership_id,sku,
		revision,description,ncm,origin,gtin,cest)
 VALUES (@org,@op,@member,@sku,@revision,@description,@ncm,@origin,@gtin,@cest)`
	profile := func() pgx.NamedArgs {
		return pgx.NamedArgs{
			"org": org, "op": product, "member": member, "sku": "FILTER", "revision": 1,
			"description": "Filtro sintético", "ncm": "01234567", "origin": "0", "gtin": "SEM GTIN", "cest": "",
		}
	}
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err = conn.Exec(ctx, declareProduct, profile())
		wantState(err, "42501")
	}
	scope(org)
	for field, invalid := range map[string][]any{
		"sku":         {"", "filter", "_FILTER", strings.Repeat("A", 41)},
		"revision":    {0, -1, int64(9007199254740992)},
		"description": {"", " test", "test ", "a\tb", "a\nb", "a\u00a0b", "a\u00adb", "a€", strings.Repeat("á", 121)},
		"ncm":         {"00000000", "1234567", "123456789", "1234567A", "１２３４５６７８"},
		"origin":      {"", "00", "9", "A"},
		"gtin":        {"", "sem gtin", "00000000", "000203043", "0020304X", "00203044", "000050301095", "0001001110001", "01002000300041"},
		"cest":        {"0000000", "123456", "12345678", "123456X"},
	} {
		for _, value := range invalid {
			args := profile()
			args[field] = value
			_, err = conn.Exec(ctx, declareProduct, args)
			wantState(err, "23514")
		}
	}
	for _, field := range []string{"op", "member"} {
		args := profile()
		args[field] = other
		_, err = conn.Exec(ctx, declareProduct, args)
		wantState(err, "23503")
	}
	run(declareProduct, profile())
	args := profile()
	args["revision"] = 2
	_, err = conn.Exec(ctx, declareProduct, args)
	wantState(err, "23505") // existing operation, new version
	args["op"], args["revision"] = correction, 1
	_, err = conn.Exec(ctx, declareProduct, args)
	wantState(err, "23505") // fresh operation, occupied SKU version
	args["revision"], args["origin"], args["cest"] = 2, "8", "0123456"
	args["description"] = strings.Repeat("á", 120)
	for _, code := range []string{"00203043", "000050301096", "0001001110002"} {
		args["gtin"] = code
		run("BEGIN")
		run(declareProduct, args)
		run("ROLLBACK")
	}
	args["gtin"] = "01002000300042"
	run(declareProduct, args)
	assertTrue(`SELECT count(*)=2 AND bool_and(isfinite(recorded_at))
		AND count(*) FILTER (WHERE revision=1 AND gtin='SEM GTIN' AND cest='' AND description='Filtro sintético')=1
		AND count(*) FILTER (WHERE revision=2 AND gtin='01002000300042' AND cest='0123456' AND ncm='01234567')=1
		FROM org_fiscal_products WHERE sku='FILTER'`)
	const insertClient = `INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at)
 VALUES ($1,$2,$3,$3,$3,decode(repeat('b',64),'hex'),$4,statement_timestamp(),statement_timestamp()+interval '90 days')`
	const insertUsage = `INSERT INTO org_fiscal_usage(org_id,term_start,term_end,plan,used) VALUES ($1,10,20,'STARTER',$2)`
	const reserve = `INSERT INTO org_fiscal_attempts(org_id,client_id,request_id) VALUES($1,$2,$3)`
	const insertRequest = `INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged) VALUES ($1,$2,$3,10,'entries/post',$3,true)`
	const revokeClient = `INSERT INTO org_fiscal_client_revocations(org_id,client_id,operation_id) VALUES ($1,$2,$3)`
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err = conn.Exec(ctx, insertClient, org, buy, member, []string{"ledger.read"})
		wantState(err, "42501")
		_, err = conn.Exec(ctx, insertUsage, org, 1)
		wantState(err, "42501")
	}
	scope(org)
	_, err = conn.Exec(ctx, insertClient, org, buy, member, []string{"billing.manage"})
	wantState(err, "23514")
	run(insertClient, org, buy, member, []string{"ledger.write"})
	_, err = conn.Exec(ctx, insertUsage, org, 25001)
	wantState(err, "23514")
	run(insertUsage, org, 0)
	run("UPDATE org_fiscal_usage SET used=used+1 WHERE term_start=10")
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err = conn.Exec(ctx, reserve, org, buy, sale)
		wantState(err, "42501")
		_, err = conn.Exec(ctx, insertRequest, org, buy, sale)
		wantState(err, "42501")
		_, err = conn.Exec(ctx, revokeClient, org, buy, checkout)
		wantState(err, "42501")
	}
	scope(org)
	run("RESET ROLE")
	run(`INSERT INTO org_fiscal_attempts(org_id,client_id,request_id,expires_at)
 VALUES($1,$2,$3,statement_timestamp()-interval '5 seconds')`, org, buy, checkout)
	run("SET ROLE " + quoted)
	_, err = conn.Exec(ctx, "UPDATE org_fiscal_attempts SET expires_at=now()")
	wantState(err, "42501")
	if err := fiscal.New(conn).ExpireFiscalAttempts(ctx, org); err != nil {
		t.Fatal(err)
	}
	assertTrue("SELECT NOT EXISTS(SELECT FROM org_fiscal_attempts)")
	run(reserve, org, buy, sale)
	run("UPDATE org_fiscal_attempts SET expires_at=now()")
	run("DELETE FROM org_fiscal_attempts")
	assertTrue("SELECT count(*)=1 FROM org_fiscal_attempts")
	run(insertRequest, org, buy, sale)
	_, err = conn.Exec(ctx, insertRequest, org, buy, sale)
	wantState(err, "23505")
	// Probe the rolling operation window with the ordinary runtime role.
	// Keep the old term, the new term and the charged original distinct.
	run("BEGIN")
	run("INSERT INTO org_fiscal_usage(org_id,term_start,term_end,plan,used) VALUES ($1,20,30,'STARTER',0)", org)
	const replay = `INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged,recorded_at)
 VALUES($1,$2,gen_random_uuid(),$3,'entries/post',$4,false,statement_timestamp()-$5::int*interval '1 second')`
	checkWindow := func(client, operation string, want bool) {
		t.Helper()
		limited, err := fiscal.New(conn).FiscalReplayLimited(ctx, fiscal.FiscalReplayLimitedParams{OrgID: org, ClientID: client, OperationID: operation})
		if err != nil || limited != want {
			t.Fatal("unexpected operation window", limited, want, err)
		}
	}
	run(replay, org, buy, 10, sale, 60)
	run(replay, org, buy, 10, sale, 0)
	checkWindow(buy, sale, false)
	run(replay, org, buy, 20, sale, 0)
	checkWindow(buy, sale, true)
	checkWindow(member, sale, true)
	checkWindow(buy, draft, false)
	scope(other)
	checkWindow(buy, sale, false)
	run("ROLLBACK")

	// Each replay here is for a different operation. Probe an untouched
	// command so only the client limit can deny it, never the two-replay cap.
	run("BEGIN")
	const peer = "00000000-0000-4000-8000-000000000109"
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 VALUES($1,$2,$3,'fiscal.client.granted','fiscal.client',$2,repeat('d',64))`, org, peer, member)
	run(`INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at)
 VALUES($1,$2,$3,$3,$3,decode(repeat('c',64),'hex'),ARRAY['ledger.write'],statement_timestamp(),statement_timestamp()+interval '1 day')`, org, peer, member)
	run(`WITH entries AS (
 INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
 SELECT $1,id,$2,'fiscal.entry.posted','fiscal.entry',id,repeat('e',64)
 FROM (SELECT gen_random_uuid() AS id FROM generate_series(1,119)) ids
 RETURNING org_id,operation_id
)
INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
 SELECT org_id,$3,gen_random_uuid(),10,'entries/post',operation_id,false FROM entries`, org, member, buy)
	checkWindow(buy, draft, false)
	run(replay, org, buy, 10, sale, 0)
	checkWindow(buy, draft, true)
	checkWindow(peer, draft, false)
	scope(other)
	checkWindow(buy, draft, false)
	run("ROLLBACK")
	run(revokeClient, org, buy, checkout)
	_, err = conn.Exec(ctx, revokeClient, org, buy, checkout)
	wantState(err, "23505")
	const insertSale = entry + `2,'SALE',2000,1000,1000,500,750,500,0,0)`
	const insertDraft = `INSERT INTO org_fiscal_drafts(org_id,operation_id,actor_membership_id,sale_id,model,recorded_at,reporting_day,reporting_zone)
		VALUES ($1,$2,$3,$4,'55','2026-02-01T03:31:00Z','2026-01-31','America/Cuiaba')`
	const insertCheckout = `INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce,link_digest,link_url_digest)
		VALUES ($1,$2,$3,'STARTER',repeat('b',64),decode(repeat('a',64),'hex'),repeat('d',64),repeat('e',64))`
	for _, wrong := range []string{"", other} {
		scope(wrong)
		assertTrue("SELECT NOT EXISTS (SELECT FROM org_fiscal_entries)")
		_, err := conn.Exec(ctx, insertSale, org, sale, member)
		wantState(err, "42501")
	}
	scope(org)
	run(insertSale, org, sale, member)
	const insertPlan = `INSERT INTO org_fiscal_schedules(org_id,operation_id,entry_id,actor_membership_id,source_revision,schedule_revision,
 face_centavos,due_dates,amounts,cumulative,recorded_at,reporting_day,reporting_zone)
 VALUES ($1,$2,$3,$4,1,1,750,$5::text::date[],$6::text::bigint[],$7::text::bigint[],'2026-02-01T03:35:00Z','2026-01-31','America/Cuiaba')`
	const due = "{2026-01-31,2026-02-28}"
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err = conn.Exec(ctx, insertPlan, org, plan, sale, member, due, "{50,700}", "{50,750}")
		wantState(err, "42501")
	}
	scope(org)
	for _, bad := range [][3]string{
		{due, "{50,699}", "{50,749}"}, {due, "{50,701}", "{50,751}"}, {due, "{50,700}", "{40,750}"},
		{due, "{750}", "{750}"}, {due, "{NULL,750}", "{0,750}"}, {due, "{50,700}", "{NULL,750}"},
		{due, "{0,750}", "{0,750}"}, {due, "[0:1]={50,700}", "{50,750}"}, {due, "{{50,700}}", "{50,750}"},
		{"{2026-01-31,2026-01-31}", "{50,700}", "{50,750}"}, {"{2026-01-31,NULL}", "{50,700}", "{50,750}"},
		{"{1999-01-31,2026-01-31}", "{50,700}", "{50,750}"}, {"{2026-01-31,2025-01-31}", "{50,700}", "{50,750}"},
	} {
		_, err = conn.Exec(ctx, insertPlan, org, plan, sale, member, bad[0], bad[1], bad[2])
		wantState(err, "23514")
	}
	_, err = conn.Exec(ctx, insertPlan, org, plan, other, member, due, "{50,700}", "{50,750}")
	wantState(err, "23503")
	run(insertPlan, org, plan, sale, member, due, "{50,700}", "{50,750}")
	_, err = conn.Exec(ctx, insertPlan, org, plan, sale, member, due, "{50,700}", "{50,750}")
	wantState(err, "23505")
	const insertCash = `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,
		kind,original_id,method,direction,amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'PIX','IN',750,$8,'2026-02-01T04:15:00Z','2026-02-01','America/Cuiaba')`
	ref := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err := conn.Exec(ctx, insertCash, org, receipt, sale, member, 1, "SETTLE", nil, ref)
		wantState(err, "42501")
	}
	scope(org)
	_, err = conn.Exec(ctx, insertCash, org, receipt, sale, member, 1, "SETTLE", nil, "synthetic-clear-reference")
	wantState(err, "23514")
	run(insertCash, org, receipt, sale, member, 1, "SETTLE", nil, ref)
	_, err = conn.Exec(ctx, insertCash, org, evidence, buy, member, 1, "SETTLE", nil, ref)
	wantState(err, "23505")
	_, err = conn.Exec(ctx, insertCash, org, evidence, buy, member, 1, "MATCH", receipt, "")
	wantState(err, "23503")
	run(insertCash, org, evidence, sale, member, 2, "MATCH", receipt, "")
	// The prior month's receivable was collected in February. Its match
	// must not be counted as a second receipt.
	for month, want := range map[time.Month]string{time.January: "0", time.February: "750"} {
		start := pgtype.Date{Time: time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC), Valid: true}
		end := pgtype.Timestamptz{Time: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Valid: true}
		flows, err := fiscal.New(conn).FiscalCashFlows(ctx, fiscal.FiscalCashFlowsParams{OrgID: org, EstablishmentID: site.Default, MonthStart: start, AsOf: end})
		if err != nil || flows.Inflow != want || flows.Net != want || flows.Outflow != "0" {
			t.Fatal("receipt moved across periods", flows, err)
		}
	}
	for _, wrong := range []string{"", other} {
		scope(wrong)
		_, err := conn.Exec(ctx, insertDraft, org, draft, member, sale)
		wantState(err, "42501")
		_, err = conn.Exec(ctx, insertCheckout, org, checkout, member)
		wantState(err, "42501")
	}
	scope(org)
	run(insertDraft, org, draft, member, sale)
	// Old binaries, an explicit legacy marker, half a reservation or a
	// recoverable URL must fail even under the ordinary runtime role.
	_, err = conn.Exec(ctx, `INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce)
        VALUES ($1,$2,$3,'STARTER',repeat('b',64),decode(repeat('a',64),'hex'))`, org, checkout, member)
	wantState(err, "23502")
	for _, invalid := range [][2]string{{"", ""}, {"", "abc"}, {"plink_wrong", "https://buy.stripe.com/test_wrong"}} {
		_, err = conn.Exec(ctx, `INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce,link_digest,link_url_digest)
        VALUES ($1,$2,$3,'STARTER',repeat('b',64),decode(repeat('a',64),'hex'),$4,$5)`, org, checkout, member, invalid[0], invalid[1])
		wantState(err, "23514")
	}
	run(insertCheckout, org, checkout, member)
	// The company is now in UTC. A 03:30Z sale originally made in Cuiabá
	// still belongs to January even though UTC already counted February.
	for month, want := range map[time.Month]int64{time.January: 2, time.February: 0} {
		report, err := fiscal.New(conn).FiscalReport(ctx, fiscal.FiscalReportParams{OrgID: org, EstablishmentID: site.Default, MonthStart: pgtype.Date{Time: time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC), Valid: true}})
		if err != nil || report.Entries != want || report.OpenDrafts != want/2 {
			t.Fatal("changed organization zone moved a posted month", month, report, err)
		}
	}
	_, err = conn.Exec(ctx, insertDraft, org, draft, member, sale)
	wantState(err, "23505")
	// Provider events have no company scope. Enforce the digest format even
	// on the runtime connection and reject the same provider event twice.
	const insertEvent = `INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,
		session_digest,subscription_digest,customer_digest,invoice_digest,intent_digest,charge_digest,
		dispute_digest,plan,status,created_unix,start_unix,end_unix,paid_unix,amount,refunded,valid,initial,cancelling,disputed)
		VALUES (repeat('c',64),decode(repeat('a',64),'hex'),'checkout.session.completed',repeat('b',64),
		'','',$1,'','','','','STARTER','complete',1,0,0,0,29990,0,false,true,false,false)`
	_, err = conn.Exec(ctx, insertEvent, "synthetic-raw-id")
	wantState(err, "23514")
	scope("")
	run(insertEvent, "")
	_, err = conn.Exec(ctx, insertEvent, "")
	wantState(err, "23505")
	scope(org)
	for _, sql := range []string{
		"TRUNCATE org_fiscal_attempts",
		"UPDATE org_fiscal_products SET origin='1'", "DELETE FROM org_fiscal_products", "TRUNCATE org_fiscal_products",
		"UPDATE org_fiscal_schedules SET face_centavos=1", "DELETE FROM org_fiscal_schedules", "TRUNCATE org_fiscal_schedules",
		"UPDATE org_fiscal_clients SET scopes=ARRAY['cash.write']", "DELETE FROM org_fiscal_clients", "TRUNCATE org_fiscal_clients",
		"UPDATE org_fiscal_client_revocations SET revoked_at=now()", "DELETE FROM org_fiscal_client_revocations", "TRUNCATE org_fiscal_client_revocations",
		"UPDATE org_fiscal_requests SET charged=false", "DELETE FROM org_fiscal_requests", "TRUNCATE org_fiscal_requests",
		"DELETE FROM org_fiscal_usage", "TRUNCATE org_fiscal_usage",
		"UPDATE org_fiscal_cash SET amount_centavos=1", "DELETE FROM org_fiscal_cash", "TRUNCATE org_fiscal_cash",
		"UPDATE org_fiscal_entries SET cost=0", "DELETE FROM org_fiscal_entries", "TRUNCATE org_fiscal_entries",
		"UPDATE org_fiscal_drafts SET model='65'", "DELETE FROM org_fiscal_drafts", "TRUNCATE org_fiscal_drafts",
		"UPDATE fiscal_checkouts SET plan='SCALE'", "DELETE FROM fiscal_checkouts", "TRUNCATE fiscal_checkouts",
		"UPDATE fiscal_stripe_events SET valid=true", "DELETE FROM fiscal_stripe_events", "TRUNCATE fiscal_stripe_events",
	} {
		_, err := conn.Exec(ctx, sql)
		wantState(err, "42501")
	}
	assertTrue(`SELECT (SELECT count(*) FROM fiscal_checkouts WHERE plan='STARTER')=1
		AND (SELECT count(*) FROM fiscal_stripe_events WHERE NOT valid)=1
		AND (SELECT count(*) FROM org_fiscal_entries)=2
		AND (SELECT count(*) FROM org_fiscal_drafts WHERE sale_id=$1 AND model='55')=1`, sale)
	const empty = `SELECT NOT EXISTS (SELECT FROM org_fiscal_attempts) AND NOT EXISTS (SELECT FROM org_fiscal_clients) AND NOT EXISTS (SELECT FROM org_fiscal_requests)
 AND NOT EXISTS (SELECT FROM org_fiscal_products)
 AND NOT EXISTS (SELECT FROM org_fiscal_client_revocations) AND NOT EXISTS (SELECT FROM org_fiscal_usage)
 AND NOT EXISTS (SELECT FROM org_fiscal_schedules) AND NOT EXISTS (SELECT FROM org_fiscal_cash) AND NOT EXISTS (SELECT FROM org_fiscal_entries)
		AND NOT EXISTS (SELECT FROM org_fiscal_drafts) AND NOT EXISTS (SELECT FROM fiscal_checkouts) AND NOT EXISTS (SELECT FROM fiscal_checkout_resolutions)`
	for _, wrong := range []string{"", other} {
		scope(wrong)
		assertTrue(empty)
	}

	// FORCE also applies to a non-superuser owner. Change ownership only after
	// checking the production privileges, on the disposable database.
	run("RESET ROLE")
	for _, name := range []string{"org_fiscal_attempts", "org_fiscal_clients", "org_fiscal_requests", "org_fiscal_client_revocations", "org_fiscal_usage",
		"org_fiscal_parties", "org_fiscal_party_details", "org_fiscal_draft_parties",
		"org_fiscal_archive", "org_fiscal_archive_holds", "org_fiscal_orders", "org_fiscal_order_lines", "org_fiscal_order_payments"} {
		run("ALTER TABLE " + pgx.Identifier{name}.Sanitize() + " OWNER TO " + quoted)
	}
	run("ALTER TABLE org_fiscal_schedules OWNER TO " + quoted)
	run("ALTER TABLE org_fiscal_products OWNER TO " + quoted)
	run("ALTER TABLE org_fiscal_cash OWNER TO " + quoted)
	run("ALTER TABLE org_fiscal_entries OWNER TO " + quoted)
	run("ALTER TABLE org_fiscal_drafts OWNER TO " + quoted)
	for _, name := range append(dpsTables, nfeTables...) {
		run("ALTER TABLE " + pgx.Identifier{name}.Sanitize() + " OWNER TO " + quoted)
	}
	run("ALTER TABLE fiscal_checkouts OWNER TO " + quoted)
	run("ALTER TABLE fiscal_checkout_resolutions OWNER TO " + quoted)
	run("SET ROLE " + quoted)
	scope(other)
	assertTrue(empty)
	scope(org)
	// Forced read/insert policies protect profile history even if UPDATE and
	// DELETE are available before grant convergence during deployment.
	assertTrue(`WITH changed AS (UPDATE org_fiscal_products SET origin='1' RETURNING 1) SELECT NOT EXISTS (SELECT FROM changed)`)
	assertTrue(`WITH removed AS (DELETE FROM org_fiscal_products RETURNING 1) SELECT NOT EXISTS (SELECT FROM removed)`)
	assertTrue(`SELECT (SELECT count(*) FROM org_fiscal_attempts)=1 AND (SELECT count(*) FROM org_fiscal_clients)=2
 AND (SELECT count(*) FROM org_fiscal_requests WHERE term_start=1)=13 AND (SELECT count(*) FROM org_fiscal_requests WHERE term_start=10)=1
 AND (SELECT count(*) FROM org_fiscal_products)=2
 AND (SELECT count(*) FROM org_fiscal_client_revocations)=1 AND (SELECT used FROM org_fiscal_usage WHERE term_start=1)=13
 AND (SELECT used FROM org_fiscal_usage WHERE term_start=10)=1
 AND (SELECT count(*) FROM org_fiscal_schedules)=1 AND (SELECT count(*) FROM org_fiscal_cash)=2 AND (SELECT count(*) FROM org_fiscal_entries)=2
		AND (SELECT count(*) FROM org_fiscal_drafts)=1 AND (SELECT count(*) FROM fiscal_checkouts)=1`)
}
