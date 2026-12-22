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

// 000337 (B-BR-EMP-661) meets stored runs: a failed step leaves the old rule,
// a retry keeps every row, and a run without a person is then accepted.
func TestFindingDetectionMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const upgrade = "000337_organization_finding_detection.sql"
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
	// Referenced rows are another migration's concern: only this table's own
	// rules matter here.
	if _, err := conn.Exec(ctx, `SET session_replication_role=replica`); err != nil {
		t.Fatal(err)
	}
	run := func(id, member string) error {
		_, err := conn.Exec(ctx, `INSERT INTO org_finding_runs(org_id,id,operation_id,period_start,period_end,state,requested_by_membership_id)
			VALUES ('00000000-0000-4000-8000-000000000337',$1,$1,'2026-01-01','2026-02-01','COMPLETED',NULLIF($2,'')::uuid)`, id, member)
		return err
	}
	const asked, scheduled = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"
	if err := run(asked, "00000000-0000-4000-8000-000000000003"); err != nil {
		t.Fatal(err)
	}
	stored := `SELECT string_agg(row_to_json(r)::text,'|' ORDER BY id) FROM org_finding_runs r`
	state := `SELECT concat_ws(' ',(SELECT attnotnull FROM pg_attribute WHERE attrelid='org_finding_runs'::regclass AND attname='requested_by_membership_id'),to_regclass('org_finding_runs_latest') IS NOT NULL)`
	before := text(stored)
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("the broken step was accepted")
	}
	if got := text(state); got != "t f" {
		t.Fatalf("a failed step left %s", got)
	}
	if run(scheduled, "") == nil {
		t.Fatal("the old rule was lost")
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if got := text(state); got != "f t" {
		t.Fatalf("created %s", got)
	}
	if after := text(stored); after != before {
		t.Fatalf("the upgrade changed stored runs:\n%s\n%s", before, after)
	}
	if err := run(scheduled, ""); err != nil {
		t.Fatal(err)
	}
}
