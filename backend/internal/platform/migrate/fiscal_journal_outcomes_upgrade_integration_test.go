//go:build integration

package migrate

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B-BR-FIS-120..125. Upgrade two interrupted sends without changing a byte.
// A failed upgrade leaves the previous rules in force and can be retried.
func TestFiscalJournalOutcomesUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const file = "000625_fiscal_journal_outcomes.sql"
	const org = "00000000-0000-4000-8000-000000000625"
	const member = "00000000-0000-4000-8000-000000000101"
	chain := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name >= file {
			break
		}
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: raw}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-journal-owner','active')`, member); err != nil {
		t.Fatal(err)
	}
	seedFiscalJournalUpgrade(t, ctx, conn, org, member)
	if _, err := conn.Exec(ctx, "SELECT set_config('anpfuel.org_id',$1,false)", org); err != nil {
		t.Fatal(err)
	}
	tables := []string{"org_fiscal_dps_jobs", "org_fiscal_dps_steps", "org_fiscal_nfe_jobs", "org_fiscal_nfe_steps"}
	rows := func(table string) (out string) {
		t.Helper()
		err := conn.QueryRow(ctx, `SELECT jsonb_agg(v ORDER BY v)::text FROM (SELECT to_jsonb(j)
			-ARRAY['command_id','attempt','prior_operation_id']-CASE WHEN $2 THEN ARRAY['prior_revision','prior_stage','prior_checks'] ELSE '{}' END AS v
			FROM `+pgx.Identifier{table}.Sanitize()+` j WHERE org_id=$1) s`, org, table[len(table)-4:] == "jobs").Scan(&out)
		if err != nil || out == "" {
			t.Fatal("read journal", table, err)
		}
		return out
	}
	before := map[string]string{}
	for _, table := range tables {
		before[table] = rows(table)
	}
	unchanged := func() {
		t.Helper()
		for _, table := range tables {
			if rows(table) != before[table] {
				t.Fatal("stored history changed in", table)
			}
		}
	}
	state := func(sql string, args ...any) string {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, sql, args...)
		var pg *pgconn.PgError
		if err != nil && !errors.As(err, &pg) {
			t.Fatal(err)
		}
		if pg == nil {
			return ""
		}
		return pg.Code
	}
	columns := func() (n int) {
		t.Helper()
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_attribute WHERE attrelid=ANY($1::text[]::regclass[]) AND NOT attisdropped
			AND attname IN ('command_id','attempt','prior_operation_id')`, tables).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	next := func(table, stage string, more int) string {
		return state(`INSERT INTO `+table+`(org_id,operation_id,actor_membership_id,revision,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
			SELECT org_id,operation_id,actor_membership_id,revision+1,$1::text,checks+$2::integer,revision,stage,checks,
			CASE WHEN $1::text='REJECTED' THEN decode(repeat('cc',36),'hex') END FROM `+table+` WHERE org_id=$3 AND stage='SENDING'`, stage, more, org)
	}

	body, err := fs.ReadFile(dbmigrations.Files, file)
	if err != nil {
		t.Fatal(err)
	}
	chain[file] = &fstest.MapFile{Data: append(append([]byte{}, body...), "\nSELECT 1/0;"...)}
	_, err = Apply(ctx, dsn, chain)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "22012" || columns() != 0 {
		t.Fatal("failed upgrade left changes", err)
	}
	unchanged()
	if code := next("org_fiscal_nfe_steps", "REJECTED", 0); code != "23514" {
		t.Fatal("previous rule lost after the failure:", code)
	}
	chain[file] = &fstest.MapFile{Data: body}
	for _, want := range []int{1, 0} {
		if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != want {
			t.Fatal("retry or replay", ids, err)
		}
	}
	unchanged()
	if columns() != 6 {
		t.Fatal("missing columns")
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT bool_and(convalidated) AND (SELECT count(*)=0 FROM org_fiscal_dps_jobs WHERE attempt<>1 OR prior_operation_id IS NOT NULL)
		AND (SELECT count(*)=8 FROM pg_policy WHERE polrelid=ANY($1::text[]::regclass[]) AND NOT polpermissive)
		AND (SELECT bool_and(relrowsecurity AND relforcerowsecurity) FROM pg_class WHERE oid=ANY($1::text[]::regclass[]))
		FROM pg_constraint WHERE conrelid=ANY($1::text[]::regclass[])`, tables).Scan(&ok); err != nil || !ok {
		t.Fatal("constraint, default, fence or RLS lost", err)
	}
	// The interrupted sends continue. They can be checked, not abandoned.
	for _, table := range []string{"org_fiscal_dps_steps", "org_fiscal_nfe_steps"} {
		for _, tc := range []struct {
			stage, code string
			more        int
		}{{"CHECKING", "", 1}, {"UNCERTAIN", "", 0}, {"REJECTED", "", 0}, {"ABANDONED", "23514", 0}, {"REVIEW", "23514", 0}, {"SENDING", "23514", 0}} {
			if code := next(table, tc.stage, tc.more); code != tc.code {
				t.Errorf("%s to %s: %q", table, tc.stage, code)
			}
		}
	}
}
