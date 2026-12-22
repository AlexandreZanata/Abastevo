//go:build integration

package migrate

import (
	"io/fs"
	"maps"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// definitions reads every function, view, trigger, constraint and index.
func definitions(t *testing.T, conn *pgx.Conn) map[string]string {
	t.Helper()
	rows, err := conn.Query(t.Context(), `
		SELECT 'function '||p.oid::regprocedure::text, pg_get_functiondef(p.oid) FROM pg_proc p
		  WHERE p.pronamespace='public'::regnamespace AND p.prokind IN ('f','p')
		    AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid=p.oid AND d.deptype='e')
		UNION ALL SELECT 'view '||viewname, definition FROM pg_views WHERE schemaname='public'
		UNION ALL SELECT 'trigger '||tgrelid::regclass::text||' '||tgname, pg_get_triggerdef(oid) FROM pg_trigger WHERE NOT tgisinternal
		UNION ALL SELECT 'constraint '||conrelid::regclass::text||' '||conname, pg_get_constraintdef(oid) FROM pg_constraint
		  WHERE connamespace='public'::regnamespace AND conrelid<>0
		UNION ALL SELECT 'index '||indexname, indexdef FROM pg_indexes WHERE schemaname='public'`)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	var name, body string
	if _, err := pgx.ForEachRow(rows, []any{&name, &body}, func() error { found[name] = body; return nil }); err != nil {
		t.Fatal(err)
	}
	return found
}

// The Pauta migrations were written against 000322 and renumbered behind
// 000357. On a database that already runs 000357 they may only add objects:
// the one definition they replace is the list of usage steps, which must keep
// every step that is already stored.
func TestPautaReleaseUpgradeFrom000357KeepsEveryDefinition(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	released, head := fstest.MapFS{}, fstest.MapFS{}
	for _, file := range files {
		raw, err := fs.ReadFile(migrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		if file < "000358" {
			released[file] = &fstest.MapFile{Data: raw}
		}
		if file < "000366" {
			head[file] = &fstest.MapFile{Data: raw}
		}
	}
	if _, err := Apply(ctx, dsn, released); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const active, leaving = "00000000-0000-4000-8000-000000000357", "00000000-0000-4000-8000-000000000358"
	exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'test-357','active'),($2,'test-358','active')`, active, leaving)
	exec(`INSERT INTO usage_daily_counts(day,step,count) VALUES
		('2026-12-20','price_reads',9),('2026-12-20','premium_status_checks',4),('2026-12-20','premium_catalog_reads',3),('2026-12-20','purchase_verifications',1)`)
	before := definitions(t, conn)

	ids, err := Apply(ctx, dsn, head)
	if err != nil || !slices.Equal(ids, []string{"000360", "000361", "000362", "000363", "000364", "000365"}) {
		t.Fatalf("upgrade applied %v: %v", ids, err)
	}
	after := definitions(t, conn)
	const steps = "constraint usage_daily_counts usage_daily_counts_step_check"
	for _, name := range slices.Sorted(maps.Keys(before)) {
		if name != steps && before[name] != after[name] {
			t.Errorf("%s changed:\n%s\n%s", name, before[name], after[name])
		}
	}
	if len(before) < 1000 || before[steps] == "" || before[steps] == after[steps] {
		t.Fatalf("compared only %d definitions", len(before))
	}

	var kept int
	if err := conn.QueryRow(ctx, `SELECT sum(count) FROM usage_daily_counts`).Scan(&kept); err != nil || kept != 17 {
		t.Fatalf("stored usage is %d: %v", kept, err)
	}
	exec(`INSERT INTO usage_daily_counts(day,step,count) VALUES ('2026-12-21','price_reads',1),('2026-12-21','visit:pauta',1),('2026-12-21','requests:MT',1),('2026-12-21','errors_5xx',1)`)
	if _, err := conn.Exec(ctx, `INSERT INTO usage_daily_counts(day,step,count) VALUES ('2026-12-21','visit:/precos/',1)`); err == nil {
		t.Fatal("a page address was stored as a step")
	}
	// An account that never bought anything still leaves.
	exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, leaving)
	if again, err := Apply(ctx, dsn, head); err != nil || len(again) != 0 {
		t.Fatalf("replay %v: %v", again, err)
	}
}
