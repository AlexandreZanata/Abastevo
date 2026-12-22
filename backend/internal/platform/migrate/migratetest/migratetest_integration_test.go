//go:build integration

package migratetest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
)

var databases int

func fresh(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("ANPFUEL_TEST_DATABASE_URL must name disposable test infrastructure")
	}
	control, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	databases++
	name := pgx.Identifier{fmt.Sprintf("migratetest_%d_%d", time.Now().UnixNano(), databases)}
	if _, err := control.Exec(ctx, "CREATE DATABASE "+name.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := control.Exec(ctx, "DROP DATABASE "+name.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
		control.Close(ctx)
	})
	location, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	return at(location, name[0])
}

func query(t *testing.T, dsn, sql string) string {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var out string
	if err := conn.QueryRow(context.Background(), sql).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// structure lists every object that the chain can create, with its definition.
const structure = `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
 SELECT format('column %s.%s %s %s %s %s %s', attrelid::regclass, attname, format_type(atttypid, atttypmod), attnotnull, attgenerated, attacl, pg_get_expr(d.adbin, d.adrelid)) AS line
  FROM pg_attribute a JOIN pg_class c ON c.oid = attrelid LEFT JOIN pg_attrdef d ON d.adrelid = attrelid AND d.adnum = attnum
  WHERE relnamespace = 'public'::regnamespace AND attnum > 0 AND NOT attisdropped
 UNION ALL SELECT format('relation %s %s %s %s %s', oid::regclass, relkind, relrowsecurity, relforcerowsecurity, relacl) FROM pg_class WHERE relnamespace = 'public'::regnamespace
 UNION ALL SELECT format('constraint %s %s %s', conrelid::regclass, conname, pg_get_constraintdef(oid)) FROM pg_constraint WHERE connamespace = 'public'::regnamespace
 UNION ALL SELECT format('index %s', pg_get_indexdef(indexrelid)) FROM pg_index JOIN pg_class ON pg_class.oid = indexrelid WHERE relnamespace = 'public'::regnamespace
 UNION ALL SELECT format('function %s %s %s', oid::regprocedure, proacl, md5(prosrc)) FROM pg_proc WHERE pronamespace = 'public'::regnamespace
 UNION ALL SELECT format('trigger %s', pg_get_triggerdef(oid)) FROM pg_trigger WHERE NOT tgisinternal
 UNION ALL SELECT format('policy %s %s %s %s %s', polrelid::regclass, polname, polcmd, pg_get_expr(polqual, polrelid), pg_get_expr(polwithcheck, polrelid)) FROM pg_policy
 UNION ALL SELECT format('statistics %s', pg_get_statisticsobjdef(oid)) FROM pg_statistic_ext
 UNION ALL SELECT format('extension %s %s', extname, extversion) FROM pg_extension
 UNION ALL SELECT format('ledger %s %s', version, checksum) FROM schema_migrations
) all_lines`

// rows compares what the chain itself inserts, table by table.
const rows = `SELECT string_agg(format('%s %s', relname, (xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM public.%I', relname), false, true, '')))[1]), E'\n' ORDER BY relname)
 FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace`

func TestACopyEqualsAMigratedDatabase(t *testing.T) {
	ctx := context.Background()
	migrated, copied := fresh(t), fresh(t)
	want, err := migrate.Apply(ctx, migrated, dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Apply(ctx, copied, dbmigrations.Files)
	if err != nil || !slices.Equal(got, want) {
		t.Fatal("a copy must report the same versions", len(got), len(want), err)
	}
	for name, sql := range map[string]string{"structure": structure, "rows": rows} {
		a, b := strings.Split(query(t, migrated, sql), "\n"), strings.Split(query(t, copied, sql), "\n")
		if len(a) < 100 || !slices.Equal(a, b) {
			for i := range min(len(a), len(b)) {
				if a[i] != b[i] {
					t.Fatalf("%s differs\nmigrated %s\ncopied   %s", name, a[i], b[i])
				}
			}
			t.Fatal(name, "differs in length", len(a), len(b))
		}
	}
	if again, err := Apply(ctx, copied, dbmigrations.Files); err != nil || len(again) != 0 {
		t.Fatal("a second call must change nothing", again, err)
	}
}

func TestAnOlderChainAndABrokenOneBehaveLikeTheRunner(t *testing.T) {
	ctx := context.Background()
	chain, err := load(dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	older := fstest.MapFS{}
	for _, item := range chain[:stride+3] {
		raw, err := dbmigrations.Files.ReadFile(item.file)
		if err != nil {
			t.Fatal(err)
		}
		older[item.file] = &fstest.MapFile{Data: raw}
	}
	dsn := fresh(t)
	if applied, err := Apply(ctx, dsn, older); err != nil || len(applied) != stride+3 {
		t.Fatal("an older chain stops at its own end", len(applied), err)
	}
	if got := query(t, dsn, "SELECT count(*)::text FROM schema_migrations"); got != fmt.Sprint(stride+3) {
		t.Fatal("ledger of the older chain", got)
	}
	// The rest arrives through the real runner, over existing data.
	if applied, err := Apply(ctx, dsn, dbmigrations.Files); err != nil || len(applied) != len(chain)-stride-3 {
		t.Fatal("an upgrade applies only what is missing", len(applied), err)
	}
	older["999999_broken.sql"] = &fstest.MapFile{Data: []byte("SELECT missing_function();")}
	dsn = fresh(t)
	if _, err := Apply(ctx, dsn, older); err == nil || !strings.Contains(err.Error(), "999999") {
		t.Fatal("a broken chain must fail at its own migration", err)
	}
	if got := query(t, dsn, "SELECT count(*)::text FROM schema_migrations"); got != fmt.Sprint(stride+3) {
		t.Fatal("a broken chain keeps what succeeded before it", got)
	}
}

func TestAPreparedDatabaseIsNeverReplaced(t *testing.T) {
	ctx := context.Background()
	dsn := fresh(t)
	query(t, dsn, "WITH made AS (SELECT 1) SELECT set_config('x.y', '1', false)")
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE TABLE kept (id int); INSERT INTO kept VALUES (7)"); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	if got := query(t, dsn, "SELECT id::text FROM kept"); got != "7" {
		t.Fatal("a table that the caller made was lost", got)
	}
}

func TestParallelCallersShareOneTemplate(t *testing.T) {
	var group sync.WaitGroup
	for range 4 {
		dsn := fresh(t)
		group.Go(func() {
			if applied, err := Apply(context.Background(), dsn, dbmigrations.Files); err != nil || len(applied) == 0 {
				t.Error("parallel copy", len(applied), err)
			}
		})
	}
	group.Wait()
}
