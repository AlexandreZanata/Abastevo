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

// 000335 and 000336 (B-BR-BO-01..37) meet a database in use: an owner session,
// an open request and a representation. A failed step leaves nothing behind, a
// retry keeps every row, and what the running version writes stays valid.
func TestBackofficeMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	upgrades := []string{"000335_backoffice_team.sql", "000336_station_request_review.sql"}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	bodies := map[string][]byte{}
	for _, name := range files {
		if bodies[name], err = fs.ReadFile(dbmigrations.Files, name); err != nil {
			t.Fatal(err)
		}
		if name < upgrades[0] {
			chain[name] = &fstest.MapFile{Data: bodies[name]}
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
	exec := func(statement string) {
		t.Helper()
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	text := func(query string) (out string) {
		t.Helper()
		if err := conn.QueryRow(ctx, query).Scan(&out); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return out
	}
	const ownerSession = `INSERT INTO admin_sessions(id,token_lookup,token_salt,token_hash,csrf_salt,csrf_hash,key_fingerprint,created_at,last_seen_at,expires_at)
		VALUES (gen_random_uuid(),encode(sha256(gen_random_uuid()::text::bytea),'hex'),repeat('s',16),repeat('a',64),repeat('s',16),repeat('b',64),repeat('c',12),now(),now(),now()+interval '8 hours')`
	exec(ownerSession)
	exec(`INSERT INTO accounts(id,alias,status) VALUES ('00000000-0000-4000-8000-000000000335','synthetic-owner','active')`)
	exec(`INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status) VALUES ('00000000-0000-4000-8000-000000000336','Posto Sintético','{}','5103403','MT','ACTIVE')`)
	exec(`INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state,policy_version)
		VALUES ('00000000-0000-4000-8000-000000000337','00000000-0000-4000-8000-000000000335','00000000-0000-4000-8000-000000000336','11222333000181','registry','administrator','profile.edit','approved','profile-v1')`)
	decide := func(kind string) error {
		_, err := conn.Exec(ctx, `INSERT INTO claim_decisions(id,claim_id,reviewer,decision,reason,policy_version,operator_cnpj,scopes)
			VALUES (gen_random_uuid(),'00000000-0000-4000-8000-000000000337','operator',$1,'motivo sintético','profile-v1','11222333000181','profile.edit')`, kind)
		return err
	}
	if err := decide("approved"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO representation_grants(id,account_id,station_id,operator_cnpj,role,scopes,version,claim_id,decision_id)
		SELECT gen_random_uuid(),account_id,station_id,operator_cnpj,role,scopes,1,id,(SELECT id FROM claim_decisions) FROM profile_claims`)
	before := text(`SELECT concat_ws('|',(SELECT row_to_json(s) FROM admin_sessions s),(SELECT row_to_json(c) FROM profile_claims c),(SELECT row_to_json(d) FROM claim_decisions d),(SELECT status FROM representation_grants))`)

	added := `SELECT concat_ws(' ',to_regclass('backoffice_roles') IS NOT NULL,to_regclass('backoffice_members') IS NOT NULL,to_regclass('profile_claims_open_queue') IS NOT NULL,
		(SELECT count(*) FROM information_schema.columns WHERE (table_name,column_name) IN (('admin_sessions','member_id'),('representation_grants','status_reason'))))`
	want := "f f f 0"
	for i, upgrade := range upgrades {
		chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, bodies[upgrade]...), "\nSELECT 1/0;"...)}
		if _, err := Apply(ctx, dsn, chain); err == nil {
			t.Fatalf("%s: the broken step was accepted", upgrade)
		}
		if got := text(added); got != want {
			t.Fatalf("%s left objects behind: %s", upgrade, got)
		}
		chain[upgrade] = &fstest.MapFile{Data: bodies[upgrade]}
		if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 {
			t.Fatalf("%s: retry=%v err=%v", upgrade, applied, err)
		}
		want = []string{"t t f 1", "t t t 2"}[i]
		if got := text(added); got != want {
			t.Fatalf("%s created %s", upgrade, got)
		}
	}
	after := text(`SELECT concat_ws('|',(SELECT row_to_json(s) FROM (SELECT id,token_lookup,token_salt,token_hash,csrf_salt,csrf_hash,key_fingerprint,created_at,last_seen_at,expires_at,revoked_at FROM admin_sessions) s),
		(SELECT row_to_json(c) FROM profile_claims c),(SELECT row_to_json(d) FROM claim_decisions d),(SELECT status FROM representation_grants))`)
	if before != after {
		t.Fatalf("the upgrade changed stored rows:\n%s\n%s", before, after)
	}
	// The running version keeps writing its rows; the new ones follow the rules.
	exec(ownerSession)
	if err := decide("needs_information"); err != nil {
		t.Fatal(err)
	}
	if err := decide("maybe"); err == nil {
		t.Fatal("an unknown decision was stored")
	}
	if got := text(`SELECT count(*)::text FROM admin_sessions WHERE member_id IS NULL`); got != "2" {
		t.Fatalf("owner sessions %s", got)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO backoffice_members(id,name,state,created_at,updated_at) VALUES (gen_random_uuid(),'Sem segredo','ACTIVE',now(),now())`); err == nil {
		t.Fatal("an active person without a key was stored")
	}
}
