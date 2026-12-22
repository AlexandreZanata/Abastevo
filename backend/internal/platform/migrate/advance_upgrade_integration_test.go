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

// 000352 (B-BR-EMP-770, 779) meets stored reimbursements: a failed step leaves
// nothing behind, a retry changes no stored row, trigger or view, and the
// statements of an older release keep both balances right.
func TestAdvanceMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const upgrade = "000352_organization_advances.sql"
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
	const org = `'00000000-0000-4000-8000-000000000352'::uuid`
	const payment = `INSERT INTO org_reimbursement_entries(org_id,expense_id,sequence,id,kind,amount_centavos,paid_on,method,note,actor_membership_id) VALUES(` + org + `,'00000000-0000-4000-8000-00000000000a',`
	run(payment + `1,'00000000-0000-4000-8000-0000000000a1','PAYMENT',250,'2026-01-02','OTHER','','00000000-0000-4000-8000-000000000005')`)
	stored := `SELECT string_agg(row_to_json(r)::text,'|' ORDER BY id) FROM org_reimbursement_entries r`
	older := `SELECT pg_get_viewdef('org_reimbursements'::regclass)||pg_get_functiondef('org_reimbursement_source'::regproc)||(SELECT string_agg(pg_get_triggerdef(oid),'|' ORDER BY tgname) FROM pg_trigger WHERE tgrelid='org_reimbursement_entries'::regclass AND NOT tgisinternal)`
	objects := `SELECT concat_ws(' ',to_regclass('org_advance_entries') IS NOT NULL,to_regclass('org_advance_movements') IS NOT NULL,to_regclass('org_advances') IS NOT NULL,to_regproc('org_advance_source') IS NOT NULL)`
	before, definitions := text(stored), text(older)
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the broken step was accepted")
	}
	if got := text(objects); got != "f f f f" {
		t.Fatalf("a failed step left %s", got)
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if got := text(objects); got != "t t t t" {
		t.Fatalf("created %s", got)
	}
	if text(stored) != before || text(older) != definitions {
		t.Fatal("the upgrade changed stored payments or their rules")
	}
	if got := text(`SELECT count(*)::text FROM org_advances`); got != "0" {
		t.Fatalf("an older payment became an advance: %s", got)
	}

	// A settled advance, then the reversal that an older release writes: it
	// knows only the reimbursement ledger.
	run(`INSERT INTO org_advance_entries(org_id,id,advance_id,kind,employee_id,amount_centavos,happened_on,method,note,actor_membership_id)
	 VALUES(` + org + `,'00000000-0000-4000-8000-0000000000d1','00000000-0000-4000-8000-0000000000d1','GIVEN','00000000-0000-4000-8000-000000000003',1000,'2026-01-01','PIX','Synthetic','00000000-0000-4000-8000-000000000005')`)
	run(payment + `2,'00000000-0000-4000-8000-0000000000a2','PAYMENT',400,'2026-01-03','OTHER','','00000000-0000-4000-8000-000000000005')`)
	run(`INSERT INTO org_advance_entries(org_id,id,advance_id,kind,payment_id,amount_centavos,happened_on,method,note,actor_membership_id)
	 VALUES(` + org + `,'00000000-0000-4000-8000-0000000000a2','00000000-0000-4000-8000-0000000000d1','SETTLEMENT','00000000-0000-4000-8000-0000000000a2',400,'2026-01-03','OTHER','','00000000-0000-4000-8000-000000000005')`)
	balance := `SELECT concat_ws(' ',given_centavos,settled_centavos,returned_centavos,open_centavos,entries) FROM org_advances`
	if got := text(balance); got != "1000 400 0 600 2" {
		t.Fatalf("settled %s", got)
	}
	run(`INSERT INTO org_reimbursement_entries(org_id,expense_id,sequence,id,kind,amount_centavos,paid_on,method,note,actor_membership_id,reversed_id)
	 VALUES(` + org + `,'00000000-0000-4000-8000-00000000000a',3,'00000000-0000-4000-8000-0000000000a3','REVERSAL',400,'2026-01-03','OTHER','Synthetic','00000000-0000-4000-8000-000000000005','00000000-0000-4000-8000-0000000000a2')`)
	if got := text(balance); got != "1000 0 0 1000 3" {
		t.Fatalf("reversed by an older release %s", got)
	}
	// The shape of each kind holds even where the guard is off.
	for name, values := range map[string]string{
		"settlement without a payment": `'00000000-0000-4000-8000-0000000000e1','00000000-0000-4000-8000-0000000000d1','SETTLEMENT',NULL,NULL,NULL,1,'OTHER','Synthetic'`,
		"giving without a person":      `'00000000-0000-4000-8000-0000000000e2','00000000-0000-4000-8000-0000000000e2','GIVEN',NULL,NULL,NULL,1,'PIX','Synthetic'`,
		"giving without a reason":      `'00000000-0000-4000-8000-0000000000e3','00000000-0000-4000-8000-0000000000e3','GIVEN','00000000-0000-4000-8000-000000000003',NULL,NULL,1,'PIX',''`,
		"reversal of nothing":          `'00000000-0000-4000-8000-0000000000e4','00000000-0000-4000-8000-0000000000d1','REVERSAL',NULL,NULL,NULL,1,'PIX','Synthetic'`,
		"no amount":                    `'00000000-0000-4000-8000-0000000000e5','00000000-0000-4000-8000-0000000000d1','RETURN',NULL,NULL,NULL,0,'PIX',''`,
	} {
		_, err := conn.Exec(ctx, `INSERT INTO org_advance_entries(org_id,happened_on,actor_membership_id,id,advance_id,kind,employee_id,payment_id,reversed_id,amount_centavos,method,note) VALUES(`+org+`,'2026-01-03','00000000-0000-4000-8000-000000000005',`+values+`)`)
		if err == nil || !strings.Contains(err.Error(), "23514") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Row security covers the table and, through it, both views.
	if got := text(`SELECT (relrowsecurity AND relforcerowsecurity)::text FROM pg_class WHERE oid='org_advance_entries'::regclass`); got != "true" {
		t.Fatalf("row security %s", got)
	}
	if got := text(`SELECT count(*)::text FROM pg_class WHERE relname IN('org_advances','org_advance_movements') AND reloptions @> ARRAY['security_invoker=true']`); got != "2" {
		t.Fatalf("views that keep row security: %s", got)
	}
}
