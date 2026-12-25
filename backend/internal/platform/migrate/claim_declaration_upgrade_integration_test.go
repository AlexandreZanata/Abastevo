//go:build integration

package migrate

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// Claims that already hold several active declarations never stop the upgrade:
// one stays active and the rule holds from then on.
func TestOneActiveDeclarationUpgradeAcceptsStoredDuplicates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const upgrade = "000478_one_active_claim_declaration.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name > upgrade {
			continue
		}
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: data}
	}
	migration := chain[upgrade]
	delete(chain, upgrade)
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// Claim 1 has two versions, claim 2 the same version twice with a document
	// on the older one, claim 3 nothing to correct, claim 4 none active.
	if _, err := conn.Exec(ctx, `
		INSERT INTO directory_stations (id, display_name) VALUES ('00000000-0000-4000-8000-000000000001', 'Posto Exemplo');
		INSERT INTO profile_claims (id, account_id, station_id, role)
		SELECT ('00000000-0000-4000-9000-00000000000' || n)::uuid, gen_random_uuid(), '00000000-0000-4000-8000-000000000001', 'manager' FROM generate_series(1, 4) n;
		INSERT INTO claim_declarations (id, claim_id, version, nonce_digest, expected_digest, declaration, state, expires_at, created_at)
		SELECT ('00000000-0000-4000-a000-0000000000' || name)::uuid, ('00000000-0000-4000-9000-00000000000' || left(name, 1))::uuid, version, 'nonce ' || name, 'digest', 'text', state, now(), now() + version * interval '1 second' + after
		FROM (VALUES ('11', 1, 'active', interval '0'), ('12', 2, 'active', interval '0'), ('21', 3, 'active', interval '0'), ('22', 3, 'active', interval '1 minute'),
			('31', 1, 'superseded', interval '0'), ('32', 2, 'active', interval '0'), ('41', 1, 'consumed', interval '0')) AS d(name, version, state, after);
		INSERT INTO claim_proofs (id, claim_id, declaration_id, sha256, bytes_size, evidence_kind, object_key, expires_at)
		VALUES (gen_random_uuid(), '00000000-0000-4000-9000-000000000002', '00000000-0000-4000-a000-000000000021', 'sha', 1, 'scan', 'key', now())`); err != nil {
		t.Fatal(err)
	}
	active := func() (out string) {
		t.Helper()
		if err := conn.QueryRow(ctx, `SELECT string_agg(right(id::text, 2), ' ' ORDER BY id) FROM claim_declarations WHERE state = 'active'`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, migration.Data...), "\nSELECT 1 / 0;\n"...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("a failure at the end was accepted")
	}
	if got := active(); got != "11 12 21 22 32" {
		t.Fatalf("a failed upgrade left %s", got)
	}
	chain[upgrade] = migration
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
		t.Fatalf("upgrade = %v, %v", applied, err)
	}
	if got := active(); got != "12 21 32" {
		t.Fatalf("active declarations %s", got)
	}
	_, err = conn.Exec(ctx, `UPDATE claim_declarations SET state = 'active' WHERE id = '00000000-0000-4000-a000-000000000011'`)
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.ConstraintName != "claim_declarations_one_active" {
		t.Fatalf("a second active declaration: %v", err)
	}
}
