//go:build integration

package migrate

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
)

// B-BR-EMP-671: a release may stop between two of its migrations, and the one
// before it serves until the next try. Its writes to an old table then run the
// triggers that the new migrations left there, which read new tables and call
// new functions. Each migration therefore brings the privileges of its objects.
func TestTheServingReleaseWritesThroughAFailedRelease(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	role := "grant_window_" + strings.TrimPrefix(dsn[strings.LastIndex(dsn, "migrate_test_"):strings.LastIndex(dsn, "?")], "migrate_test_")
	name := pgx.Identifier{role}.Sanitize()
	chain, file, sql := chainBefore(t, "market_pro.sql")
	if _, added, err := ApplyRelease(ctx, dsn, chain, roles.RuntimeGrants, role); err != nil || added != 0 {
		t.Fatal("a database without the login", added, err)
	}
	admin := upgradeConn(t, ctx, dsn)
	exec := func(statement string) {
		t.Helper()
		if _, err := admin.Exec(ctx, statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	// The release that serves lacks nothing on the objects that it knows.
	exec("CREATE ROLE " + name + " LOGIN NOINHERIT PASSWORD 'synthetic'; GRANT USAGE ON SCHEMA public TO " + name +
		"; GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + name +
		"; GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO " + name)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error(err)
		}
	})
	const account = "00000000-0000-4000-8000-0000000000a1"
	exec(`INSERT INTO accounts(id, alias, status) VALUES ('` + account + `', 'synthetic', 'active')`)

	// A published migration, then one with a closed function and a table that no
	// release may touch, then one that stops the release.
	chain[file] = &fstest.MapFile{Data: sql}
	chain["000531_later.sql"] = &fstest.MapFile{Data: []byte(`
		CREATE TABLE later_notes(account_id uuid NOT NULL, note text NOT NULL);
		CREATE TABLE later_closed(id bigserial PRIMARY KEY);
		CREATE FUNCTION later_note(uuid) RETURNS text LANGUAGE sql SET search_path = pg_catalog AS 'SELECT $1::text';
		REVOKE ALL ON FUNCTION later_note(uuid) FROM PUBLIC;
		CREATE FUNCTION keep_later_note() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $$
			BEGIN INSERT INTO public.later_notes VALUES (NEW.id, public.later_note(NEW.id)); RETURN NEW; END $$;
		CREATE TRIGGER keep_later_note AFTER UPDATE ON accounts FOR EACH ROW EXECUTE FUNCTION keep_later_note();`)}
	chain["000532_broken.sql"] = &fstest.MapFile{Data: []byte(`SELECT 1 / 0`)}
	script := grantsSchema.ReplaceAllString(roles.RuntimeGrants, "-- Schema version: 000532.") +
		"GRANT SELECT, INSERT ON TABLE public.later_notes TO :\"runtime_role\";\n" +
		"GRANT EXECUTE ON FUNCTION public.later_note(uuid) TO :\"runtime_role\";\n"
	if applied, added, err := ApplyRelease(ctx, dsn, chain, script, role); err == nil || !strings.Contains(err.Error(), "000532") || len(applied) != 0 || added != 0 {
		t.Fatal("the release did not stop at the broken migration", applied, added, err)
	}

	location, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	location.User = url.UserPassword(role, "synthetic")
	serving := upgradeConn(t, ctx, location.String())
	// The statement of the published release that closes an account.
	if tag, err := serving.Exec(ctx, `UPDATE accounts SET status = 'deleted' WHERE id = $1`, account); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("the release that serves cannot close an account:", err)
	}
	held := func(object, privilege string) (held bool) {
		t.Helper()
		if err := admin.QueryRow(ctx, `SELECT has_table_privilege($1, $2, $3)`, role, object, privilege).Scan(&held); err != nil {
			t.Fatal(err)
		}
		return held
	}
	for object, want := range map[string]string{"market_pro_orders": "SELECT INSERT UPDATE", "later_notes": "SELECT INSERT", "later_closed": ""} {
		for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE"} {
			if got := held(object, privilege); got != strings.Contains(want, privilege) {
				t.Errorf("%s on %s: %v, want only %q", privilege, object, got, want)
			}
		}
	}

	// The next try goes on from there and gives nothing twice.
	chain["000532_broken.sql"] = &fstest.MapFile{Data: []byte(`CREATE TABLE later_words(id int); GRANT SELECT ON later_words TO ` + name)}
	script += "GRANT SELECT, INSERT ON TABLE public.later_words TO :\"runtime_role\";\n"
	if applied, added, err := ApplyRelease(ctx, dsn, chain, script, role); err != nil || len(applied) != 1 || added != 1 {
		t.Fatal("the second try", applied, added, err)
	}
}
