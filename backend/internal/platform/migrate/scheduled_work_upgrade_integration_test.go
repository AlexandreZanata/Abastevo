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

// 000410 (B-BR-EMP-851, 853) meets stored findings and schedules: a failed step
// leaves nothing, a retry keeps every row, stored schedules stay idle and the
// overdue query reads its index.
func TestScheduledWorkMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const upgrade = "000410_organization_scheduled_work.sql"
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
	exec := func(query string) {
		t.Helper()
		if _, err := conn.Exec(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// Referenced rows are another migration's concern: only these tables' own
	// rules matter here.
	exec(`SET session_replication_role=replica`)
	const org = `'00000000-0000-4000-8000-000000000410'`
	exec(`INSERT INTO org_report_schedules(org_id,id,operation_id,owner_membership_id,report_kind,cadence,state)
		VALUES(` + org + `,gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),'ANY_OLD_TEXT','DAILY','ACTIVE')`)
	// Many answered questions and few waiting ones, as after months of use.
	exec(`INSERT INTO org_findings(org_id,id,finding_type,subject_key,severity,state,title,non_proof_note,decision_reason,created_at)
		SELECT ` + org + `,gen_random_uuid(),'FT-001','s:'||n,'LOW',CASE WHEN n%100=0 THEN 'OPEN' ELSE 'EXPLAINED' END,'Synthetic','Synthetic','Synthetic',now()-interval '30 days'
		FROM generate_series(1,20000) n`)
	stored := `SELECT (SELECT string_agg(concat_ws('/',report_kind,cadence,state,revision),'|') FROM org_report_schedules)||' '||(SELECT count(*)::text||' '||sum(revision) FROM org_findings)`
	state := `SELECT concat_ws(' ',to_regclass('org_report_schedule_runs') IS NOT NULL,to_regclass('org_findings_overdue_idx') IS NOT NULL,
		EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='org_findings'::regclass AND attname='escalated_at'))`
	before := text(stored)
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the broken step was accepted")
	}
	if got := text(state); got != "f f f" {
		t.Fatalf("a failed step left %s", got)
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if got := text(state); got != "t t t" {
		t.Fatalf("created %s", got)
	}
	if after := text(stored); after != before {
		t.Fatalf("the upgrade changed stored rows:\n%s\n%s", before, after)
	}
	if got := text(`SELECT concat_ws(' ',count(next_due_at),(SELECT count(escalated_at) FROM org_findings)) FROM org_report_schedules`); got != "0 0" {
		t.Fatal("a stored row became due or told", got)
	}
	exec(`UPDATE org_report_schedules SET state='ENDED'`)
	if _, err := conn.Exec(ctx, `UPDATE org_report_schedules SET next_due_at=now()`); err == nil {
		t.Fatal("an ended schedule became due")
	}
	exec(`ANALYZE org_findings`)
	rows, err := conn.Query(ctx, `EXPLAIN SELECT id FROM org_findings WHERE org_id=`+org+` AND state='OPEN' AND assigned_membership_id IS NULL
		AND escalated_at IS NULL AND created_at<=now()-interval '15 days' ORDER BY created_at,id LIMIT 500`)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	t.Log(strings.Join(plan, "\n"))
	if !strings.Contains(strings.Join(plan, "\n"), "org_findings_overdue_idx") {
		t.Fatal("the overdue findings are read without their index")
	}
}
