//go:build integration

package migrate

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// The two SQL copies of the CPF shape (B-BR-017) follow the shared examples
// after an upgrade that fails, leaves nothing behind and is run again. A stored
// trip plan that the new shape refuses stops the upgrade.
func TestCPFShapeUpgradeRecoversAndFollowsTheSharedExamples(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const search, plans = "000460_station_search_cpf_shape.sql", "000461_trip_plan_cpf_shape.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name >= search {
			continue
		}
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: data}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	raw, err := os.ReadFile("../../../../contracts/testdata/privacy/cpf-shape-v1.psv")
	if err != nil {
		t.Fatal(err)
	}
	examples := strings.Split(strings.TrimSpace(string(raw)), "\n")[1:]
	if len(examples) < 25 {
		t.Fatalf("%d examples", len(examples))
	}
	for i, example := range examples {
		text := strings.Split(example, "|")[0]
		if _, err := conn.Exec(ctx, `INSERT INTO directory_stations(id,display_name,legal_name) VALUES (gen_random_uuid(),$1,$2)`, text, map[bool]*string{true: &text}[i%2 == 0]); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (out string) {
		t.Helper()
		if err := conn.QueryRow(ctx, `SELECT concat_ws(E'\n',
			(SELECT string_agg(to_jsonb(s)::text, E'\n' ORDER BY id) FROM directory_stations s),
			(SELECT string_agg(pg_get_expr(adbin, adrelid), '') FROM pg_attrdef WHERE adrelid = 'directory_stations'::regclass),
			pg_get_functiondef('org_trip_mission_plan_text_valid(text)'::regprocedure),
			(SELECT string_agg(conname || pg_get_constraintdef(oid) || convalidated, E'\n' ORDER BY conname) FROM pg_constraint
			 WHERE conrelid IN ('org_trip_mission_plans'::regclass, 'org_trip_mission_plan_stops'::regclass)),
			(SELECT string_agg(indexdef, E'\n' ORDER BY indexname) FROM pg_indexes WHERE tablename = 'directory_stations'),
			(SELECT string_agg(version, ' ' ORDER BY version) FROM schema_migrations))`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Each upgrade that fails at its end leaves the schema and the rows as they were.
	for _, name := range []string{search, plans} {
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		before := state()
		chain[name] = &fstest.MapFile{Data: append(append([]byte{}, data...), "\nSELECT 1 / 0;\n"...)}
		if _, err := Apply(ctx, dsn, chain); err == nil || !strings.Contains(err.Error(), "22012") {
			t.Fatalf("%s: injected failure: %v", name, err)
		}
		if after := state(); after != before {
			t.Fatalf("%s left something behind:\n%s", name, after)
		}
		chain[name] = &fstest.MapFile{Data: data}
		if name == plans {
			refuseStoredPlan(ctx, t, conn, dsn, chain, state)
		}
		if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 || applied[0] != name[:6] {
			t.Fatalf("%s: recovery %v %v", name, applied, err)
		}
	}
	if again, err := Apply(ctx, dsn, chain); err != nil || len(again) != 0 {
		t.Fatalf("replay %v %v", again, err)
	}

	for i, example := range examples {
		cells := strings.Split(example, "|")
		text, without, why := cells[0], cells[1], cells[2]
		want := without + "\n"
		if i%2 == 0 {
			want += without
		}
		var got string
		if err := conn.QueryRow(ctx, `SELECT public_search_name FROM directory_stations WHERE display_name=$1`, text).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q is searched as %q, want %q, err=%v", why, text, got, want, err)
		}
		var valid bool
		if err := conn.QueryRow(ctx, `SELECT org_trip_mission_plan_text_valid($1)`, text).Scan(&valid); err != nil || valid != (text == without) {
			t.Errorf("%s: plan text %q valid=%v err=%v", why, text, valid, err)
		}
	}
}

// refuseStoredPlan stores a plan that only the new shape refuses. The replica
// role skips the triggers and keys of a real plan, never its checks.
func refuseStoredPlan(ctx context.Context, t *testing.T, conn *pgx.Conn, dsn string, chain fs.FS, state func() string) {
	t.Helper()
	const org, row = "00000000-0000-0000-0000-0000000000c1", `SET LOCAL session_replication_role = replica;`
	for _, stored := range []struct{ insert, constraint string }{
		{`INSERT INTO org_trip_mission_plans(org_id,mission_id,revision,operation_id,destination_text,reason,load_kind,planned_by,planned_by_membership_id)
		  VALUES ('` + org + `','` + org + `',2,'` + org + `','Casa 123456789-09','Entrega','NONE','` + org + `','` + org + `')`, "org_trip_mission_plans_destination_text_check"},
		{`INSERT INTO org_trip_mission_plan_stops(org_id,mission_id,revision,sequence,place_text)
		  VALUES ('` + org + `','` + org + `',2,1,'Contato 123456789-09')`, "org_trip_mission_plan_stops_place_text_check"},
	} {
		if _, err := conn.Exec(ctx, "BEGIN;"+row+stored.insert+";COMMIT"); err != nil {
			t.Fatal(err)
		}
		before := state()
		var refused *pgconn.PgError
		if _, err := Apply(ctx, dsn, chain); !errors.As(err, &refused) || refused.Code != "23514" || refused.ConstraintName != stored.constraint || strings.Contains(err.Error(), "123456789") {
			t.Fatalf("a stored text with the new shape: %v", err)
		}
		if after := state(); after != before {
			t.Fatalf("the refused upgrade left something behind:\n%s", after)
		}
		if _, err := conn.Exec(ctx, "BEGIN;"+row+"DELETE FROM org_trip_mission_plan_stops; DELETE FROM org_trip_mission_plans;COMMIT"); err != nil {
			t.Fatal(err)
		}
	}
}
