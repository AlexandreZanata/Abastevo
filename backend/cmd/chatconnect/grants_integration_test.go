//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// Each fixture has its own database. Give the server a fresh, ordinary login
// that inherits only the chat script's grants. Never use the migration owner
// to exercise the portal, OAuth, or the ranking reader.
func chatRuntime(t *testing.T, f *orgtest.Fixture) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	raw, err := os.ReadFile("../../../infra/db/chat-role.sql")
	if err != nil {
		t.Fatal(err)
	}
	role := f.RuntimeRole + "_chat"
	user := role + "_user"
	group := pgx.Identifier{role}.Sanitize()
	login := pgx.Identifier{user}.Sanitize()
	sql := strings.ReplaceAll(string(raw), "abastevo_chat", role)
	for range 2 {
		if _, err := f.Admin.Exec(ctx, sql); err != nil {
			t.Fatalf("install chat group: %v", err)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := f.Admin.Exec(ctx, "DROP ROLE IF EXISTS "+login+"; DROP OWNED BY "+group+"; DROP ROLE "+group); err != nil {
			t.Errorf("clean up chat roles: %v", err)
		}
	})
	// This random test password uses only base32 characters.
	secret := rand.Text()
	if _, err := f.Admin.Exec(ctx, "CREATE ROLE "+login+" LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '"+secret+"'; GRANT "+group+" TO "+login); err != nil {
		t.Fatal("create isolated chat login")
	}
	pool := f.ScriptRuntimePool(t, user, secret, 4)
	var allowed bool
	err = pool.QueryRow(ctx, `SELECT NOT rolcanlogin AND NOT rolsuper AND NOT rolbypassrls AND NOT rolcreatedb
		AND NOT rolcreaterole AND NOT rolreplication
		AND NOT has_schema_privilege('public', 'CREATE')
		AND NOT has_any_column_privilege('organizations','SELECT')
		AND NOT has_any_column_privilege('account_addresses','SELECT')
		AND NOT has_any_column_privilege('account_key_credentials','UPDATE,INSERT')
		AND NOT has_column_privilege('accounts','status','UPDATE')
		AND NOT has_column_privilege('account_session_families','access_hash','UPDATE')
		AND NOT has_table_privilege('account_session_families','DELETE,TRUNCATE')
		AND NOT has_any_column_privilege('official_station_prices','UPDATE,INSERT')
		AND NOT has_column_privilege('directory_stations','address','SELECT')
		FROM pg_catalog.pg_roles WHERE rolname=$1`, role).Scan(&allowed)
	if err != nil || !allowed {
		t.Fatal("invalid chat grants", err)
	}
	return pool
}
