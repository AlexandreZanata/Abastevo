//go:build integration

package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B-BR-FIS-191. Every Fiscal relation is a history, a counter or a permit. A
// migration that adds one must say here which.
var (
	fiscalHistory = []string{
		"fiscal_checkouts", "fiscal_stripe_events", "org_fiscal_cash", "org_fiscal_client_revocations", "org_fiscal_clients",
		"org_fiscal_drafts", "org_fiscal_entries", "org_fiscal_products", "org_fiscal_requests", "org_fiscal_schedules",
	}
	// Migration 620 removed the inherited grants; only a release gives back reading and appending.
	fiscalResolutions = []string{"fiscal_checkout_resolutions"}
	fiscalClosed      = []string{ // the private journals, B-BR-FIS-035 and 039: nothing for the serving role
		"org_fiscal_dps_jobs", "org_fiscal_dps_series", "org_fiscal_dps_steps",
		"org_fiscal_nfe_issuers", "org_fiscal_nfe_jobs", "org_fiscal_nfe_series", "org_fiscal_nfe_steps",
	}
	// Histories younger than migration 640: what the serving role holds when the
	// migrations end, and after the grants of a release. Their own migration
	// removes the inherited grants.
	fiscalLater = map[string][2]string{
		"org_fiscal_orders":                 {"", "r,a"},
		"org_fiscal_order_lines":            {"", "r,a"},
		"org_fiscal_order_payments":         {"", "r,a"},
		"org_fiscal_archive":                {"r", "r"}, // B-BR-FIS-251
		"org_fiscal_archive_holds":          {"r,a", "r,a"},
		"org_fiscal_document_states":        {"", "r"}, // B-BR-FIS-246
		"org_fiscal_documents":              {"", "r"}, // B-BR-FIS-244
		"org_fiscal_draft_parties":          {"r,a", "r,a"},
		"org_fiscal_parties":                {"r,a", "r,a"},
		"org_fiscal_default_establishments": {"", "r,a"}, // B-BR-FIS-201
		"org_fiscal_event_jobs":             {"", ""},    // the restricted operator only, B-BR-FIS-215
		"org_fiscal_event_returns":          {"", ""},
		"org_fiscal_event_steps":            {"", ""},
	}
	fiscalState = []string{
		"fiscal_journal_permits", // administrator only, B-BR-FIS-042
		"org_fiscal_attempts",    // expired reservations are pruned, B-BR-FIS-019
		"org_fiscal_usage",       // counters of one term, B-BR-FIS-037
		// Values of a person, deleted only by an erasure, B-BR-FIS-236.
		"org_fiscal_party_details",
	}
)

// Reproduce an operator who applied the runtime role before Fiscal existed:
// its default privileges reach every table that a migration creates later.
func TestFiscalHistoryRefusesChangesUnderDefaultPrivileges(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const protection = "000640_fiscal_append_only.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	through := func(limit string) {
		t.Helper()
		for _, file := range files {
			if raw, err := fs.ReadFile(dbmigrations.Files, file); err != nil {
				t.Fatal(err)
			} else if file < limit {
				chain[file] = &fstest.MapFile{Data: raw}
			}
		}
		if _, err := Apply(ctx, dsn, chain); err != nil {
			t.Fatal(err)
		}
	}
	through("000600")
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
	answer := func(sql string, args ...any) (value string) {
		t.Helper()
		if err := conn.QueryRow(ctx, sql, args...).Scan(&value); err != nil {
			t.Fatal(sql, err)
		}
		return value
	}
	state := func(sql string, args ...any) string {
		t.Helper()
		_, err := conn.Exec(ctx, sql, args...)
		var failure *pgconn.PgError
		if err != nil && !errors.As(err, &failure) {
			t.Fatal(sql, err)
		}
		if failure != nil {
			return failure.Code
		}
		return ""
	}
	role := fmt.Sprintf("fiscal_defaults_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{role}.Sanitize()
	run("CREATE ROLE " + quoted + " NOLOGIN NOSUPERUSER NOBYPASSRLS")
	defer func() {
		if _, err := conn.Exec(context.Background(), "RESET ROLE; DROP OWNED BY "+quoted+"; DROP ROLE "+quoted); err != nil {
			t.Error(err)
		}
	}()
	run("GRANT USAGE ON SCHEMA public TO " + quoted)
	run("ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO " + quoted)
	through(protection)
	const rights = `SELECT concat_ws(',',CASE WHEN has_any_column_privilege($1::name,$2::text,'SELECT') THEN 'r' END,
		CASE WHEN has_any_column_privilege($1::name,$2::text,'INSERT') THEN 'a' END,
		CASE WHEN has_any_column_privilege($1::name,$2::text,'UPDATE') THEN 'w' END,
		CASE WHEN has_table_privilege($1::name,$2::text,'DELETE') THEN 'd' END,
		CASE WHEN has_table_privilege($1::name,$2::text,'TRUNCATE') THEN 't' END)`
	holds := func(when, want string, tables ...string) {
		t.Helper()
		for _, table := range tables {
			if got := answer(rights, role, table); got != want {
				t.Errorf("%s the serving role holds %q on %s, want %q", when, got, table, want)
			}
		}
	}
	journals := []string{"org_fiscal_dps_jobs", "org_fiscal_dps_series", "org_fiscal_dps_steps"}
	holds("before the protection", "r,a,w,d", slices.Concat(fiscalHistory, journals, []string{"org_fiscal_usage"})...)
	if t.Failed() {
		t.Fatal("the fixture does not reproduce the inherited grants")
	}
	// Grants that a person made by hand: to PUBLIC, on one column and TRUNCATE.
	run("GRANT TRUNCATE ON org_fiscal_usage, org_fiscal_dps_steps, org_fiscal_entries TO " + quoted)
	run("GRANT DELETE ON org_fiscal_usage, org_fiscal_dps_jobs TO PUBLIC")
	run("GRANT SELECT (source_box) ON org_fiscal_dps_jobs TO PUBLIC")

	// A failure at the end of the migration leaves the previous state whole.
	body, err := fs.ReadFile(dbmigrations.Files, protection)
	if err != nil {
		t.Fatal(err)
	}
	policies := `SELECT string_agg(polname||polcmd::text,' ' ORDER BY polname) FROM pg_policy WHERE polrelid::regclass::text ~ 'fiscal'`
	before := answer(policies)
	chain[protection] = &fstest.MapFile{Data: append(slices.Clone(body), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the interrupted migration was recorded")
	}
	if answer(policies) != before {
		t.Fatal("an interrupted migration left partial protection")
	}
	holds("after the interrupted migration", "r,a,w,d,t", "org_fiscal_entries", "org_fiscal_dps_steps", "org_fiscal_usage")
	// Right after the migration, before any role script runs again.
	chain[protection] = &fstest.MapFile{Data: body}
	if ids, err := Apply(ctx, dsn, chain); err != nil || !slices.Equal(ids, []string{"000640"}) {
		t.Fatal(ids, err)
	}
	const migrated = "right after the migration"
	holds(migrated, "r,a", fiscalHistory...)
	holds(migrated, "", slices.Concat(fiscalResolutions, fiscalClosed)...)
	holds(migrated, "r,a,w", "org_fiscal_usage")
	limited := func(tables ...string) {
		t.Helper()
		for _, table := range tables {
			if got := answer(`SELECT relrowsecurity::text||relforcerowsecurity||(SELECT string_agg(DISTINCT polcmd::text,'' ORDER BY polcmd::text)
				FROM pg_policy WHERE polrelid=c.oid) FROM pg_class c WHERE oid=$1::text::regclass`, table); got != "truetruear" {
				t.Errorf("%s is not limited to reading and appending: %s", table, got)
			}
		}
	}
	limited(slices.Concat(fiscalHistory, fiscalResolutions, fiscalClosed)...)

	// B-BR-FIS-193. The action list grows from its current definition, so an
	// action that another release added first survives.
	const status = "000641_fiscal_operation_status.sql"
	through(status)
	rules := `SELECT string_agg(conname||pg_get_constraintdef(oid),' ' ORDER BY conname) FROM pg_constraint
		WHERE conrelid='org_fiscal_requests'::regclass AND contype='c'`
	run(`ALTER TABLE org_fiscal_requests DROP CONSTRAINT org_fiscal_requests_action_check,
		ADD CONSTRAINT org_fiscal_requests_action_check CHECK (action IN ('report/read','another/release'))`)
	earlier := answer(rules)
	if body, err = fs.ReadFile(dbmigrations.Files, status); err != nil {
		t.Fatal(err)
	}
	chain[status] = &fstest.MapFile{Data: append(slices.Clone(body), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil || answer(rules) != earlier {
		t.Fatal("an interrupted status migration changed the receipts", err)
	}
	chain[status] = &fstest.MapFile{Data: body}
	if ids, err := Apply(ctx, dsn, chain); err != nil || !slices.Equal(ids, []string{"000641"}) {
		t.Fatal(ids, err)
	}
	for _, action := range []string{"another/release", "report/read", "operations/read"} {
		if !strings.Contains(answer(rules), "'"+action+"'") {
			t.Fatal("the status migration lost an action", action)
		}
	}

	// Later releases, their grants included, must not reopen it.
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	later := slices.Sorted(maps.Keys(fiscalLater))
	for _, table := range later {
		holds("before the grants of a release", fiscalLater[table][0], table)
		limited(table)
	}
	holds("before the grants of a release", "r,a,d", "org_fiscal_party_details")
	if change, err := GrantRuntime(ctx, dsn, roles.RuntimeGrants, roles.ServedGrants, role); err != nil || !change.Applied {
		t.Fatal(change, err)
	}
	known := slices.Sorted(slices.Values(slices.Concat(fiscalHistory, fiscalResolutions, later, fiscalClosed, fiscalState)))
	rows, err := conn.Query(ctx, `SELECT relname::text FROM pg_class WHERE relnamespace='public'::regnamespace AND relkind IN ('r','p')
		AND relname ~ '^(org_)?fiscal_' ORDER BY relname`)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if !slices.Equal(found, known) {
		t.Errorf("classify every Fiscal relation as history or state: have %v, know %v", found, known)
	}
	const released = "after the grants of a release"
	holds(released, "r,a", slices.Concat(fiscalHistory, fiscalResolutions)...)
	for _, table := range later {
		limited(table)
	}
	holds(released, "", slices.Concat(fiscalClosed, []string{"fiscal_journal_permits"})...)
	holds(released, "r,a,w", "org_fiscal_usage")
	holds(released, "r,a,w,d", "org_fiscal_attempts")

	holds(released, "r,a,d", "org_fiscal_party_details")
	for table, want := range map[string]string{"org_fiscal_parties": "truetruear", "org_fiscal_draft_parties": "truetruear", "org_fiscal_party_details": "truetrueadr"} {
		if got := answer(`SELECT relrowsecurity::text||relforcerowsecurity||(SELECT string_agg(DISTINCT polcmd::text,'' ORDER BY polcmd::text)
			FROM pg_policy WHERE polrelid=c.oid) FROM pg_class c WHERE oid=$1::text::regclass`, table); got != want {
			t.Errorf("%s has the policies %s", table, got)
		}
	}

	for _, table := range later {
		holds(released, fiscalLater[table][1], table)
		if answer(`SELECT has_table_privilege($1::name,$2::text,'REFERENCES,TRIGGER,MAINTAIN')::text`, role, table) != "false" {
			t.Errorf("the serving login can change or maintain dependencies of %s", table)
		}
	}

	const org, other = "00000000-0000-4000-8000-000000000640", "00000000-0000-4000-8000-000000000641"
	const member, first, second = "00000000-0000-4000-8000-000000000642", "00000000-0000-4000-8000-000000000643", "00000000-0000-4000-8000-000000000644"
	scope := func(id string) { t.Helper(); run("SELECT set_config('anpfuel.org_id',$1,false)", id) }
	scope(org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES($1,true,'Synthetic','UTC','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state) VALUES($1,$2,$2,'EXISTING_ACCOUNT','INVITED')`, org, member)
	for _, id := range []string{first, second} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.entry.posted','fiscal.entry',$2,repeat('a',64))`, org, id, member)
	}
	const post = `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,recorded_at,reporting_day,reporting_zone,
		sequence_no,kind,quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment)
		VALUES($1,$2,$3,'','',statement_timestamp(),(statement_timestamp() AT TIME ZONE 'UTC')::date,'UTC',$4,'EXPENSE',0,0,0,0,0,0,100,0)`
	const event = `INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,session_digest,subscription_digest,
		customer_digest,invoice_digest,intent_digest,charge_digest,dispute_digest,plan,status,created_unix,start_unix,end_unix,paid_unix,
		amount,refunded,valid,initial,cancelling,disputed) VALUES(repeat('a',64),decode(repeat('00',32),'hex'),'invoice.paid','','','','','','','','',
		'','',1,0,0,0,0,0,true,false,false,false)`
	run("SET ROLE " + quoted)
	run(post, org, first, member, 1)
	run(event)
	if answer("SELECT count(*)::text FROM org_fiscal_entries") != "1" || answer("SELECT count(*)::text FROM fiscal_stripe_events") != "1" {
		t.Fatal("the serving role cannot read its own history")
	}
	scope(other)
	if answer("SELECT count(*)::text FROM org_fiscal_entries") != "0" {
		t.Fatal("history of another company is visible")
	}
	if got := state(post, org, second, member, 2); got != "42501" {
		t.Fatal("appended to another company", got)
	}
	scope(org)
	for _, table := range slices.Concat(fiscalHistory, later) {
		name := pgx.Identifier{table}.Sanitize()
		column := "org_id"
		if table == "fiscal_stripe_events" {
			column = "amount"
		}
		for _, sql := range []string{"UPDATE " + name + " SET " + column + "=" + column, "DELETE FROM " + name, "TRUNCATE " + name} {
			if got := state(sql); got != "42501" {
				t.Errorf("%s answered %q", sql, got)
			}
		}
	}
	// The program counts a term by inserting and updating; it never deletes one.
	counted := fiscal.RecordFiscalOutcomeParams{OrgID: org, TermStart: 1, TermEnd: 10, Plan: "STARTER", ObservedFrom: 1, Outcome: "charged", Allowance: 25000}
	for want := range int64(2) {
		if used, err := fiscal.New(conn).RecordFiscalOutcome(ctx, counted); err != nil || used != want+1 {
			t.Fatal("the serving role cannot count a request", used, err)
		}
	}
	for _, sql := range []string{"DELETE FROM org_fiscal_usage", "TRUNCATE org_fiscal_usage"} {
		if got := state(sql); got != "42501" {
			t.Errorf("%s answered %q", sql, got)
		}
	}
	// A mistaken manual grant still changes nothing: no policy allows it.
	run("RESET ROLE")
	run("GRANT UPDATE, DELETE ON org_fiscal_entries, fiscal_stripe_events TO " + quoted)
	run("SET ROLE " + quoted)
	for _, sql := range []string{"UPDATE org_fiscal_entries SET expense=1", "DELETE FROM org_fiscal_entries",
		"UPDATE fiscal_stripe_events SET amount=1", "DELETE FROM fiscal_stripe_events"} {
		if tag, err := conn.Exec(ctx, sql); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("%s changed %d rows: %v", sql, tag.RowsAffected(), err)
		}
	}
	run("RESET ROLE")
	if answer("SELECT string_agg(expense::text,',') FROM org_fiscal_entries WHERE org_id=$1", org) != "100" || answer("SELECT amount::text FROM fiscal_stripe_events") != "0" {
		t.Fatal("history changed")
	}
	// The erasure exception: only the migration owner removes history.
	run("DELETE FROM org_fiscal_entries WHERE org_id=$1", org)
	if answer("SELECT count(*)::text FROM org_fiscal_entries") != "0" {
		t.Fatal("the owner lost the documented erasure path")
	}
}
