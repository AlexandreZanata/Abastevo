//go:build integration

package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

// 000383-000385 (B-BR-COIN-01..20) add the coin tables, the presence band and
// the coin time. A failed upgrade leaves no object of its own file behind, a
// retry applies over existing accounts, invalid rows are refused, the ledger
// is append-only and the triggers erase only the deleted account.
func TestAbastevoCoinsMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	upgrades := []string{"000383_abastevo_coins.sql", "000384_photo_capture_presence.sql", "000385_premium_coin_time.sql"}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		body, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name < upgrades[0] {
			chain[name] = &fstest.MapFile{Data: read(name)}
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	const kept, deleted = "00000000-0000-4000-8000-000000000371", "00000000-0000-4000-8000-000000000372"
	const station = "00000000-0000-4000-8000-000000000373"
	exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-kept','active'),($2,'synthetic-deleted','active')`, kept, deleted)
	exec(`INSERT INTO directory_stations(id,display_name) VALUES ($1,'Posto Sintético')`, station)

	objects := func() (names []string) {
		rows, err := conn.Query(ctx, `SELECT relname::text FROM pg_class WHERE relname LIKE 'coin\_%' OR relname LIKE 'premium\_coin%'
			UNION ALL SELECT proname::text FROM pg_proc WHERE proname LIKE 'coin\_%' OR proname LIKE 'premium\_coin%'
			UNION ALL SELECT tgname::text FROM pg_trigger WHERE tgname LIKE 'coin\_%' OR tgname LIKE 'premium\_coin%'
			UNION ALL SELECT attname::text FROM pg_attribute WHERE attname='presence_band' ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		if names, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		return names
	}
	for _, name := range upgrades {
		before := objects()
		chain[name] = &fstest.MapFile{Data: append(slices.Clone(read(name)), "\nSELECT 1 / 0;\n"...)}
		if _, err := Apply(ctx, dsn, chain); err == nil {
			t.Fatalf("%s: injected failure committed", name)
		}
		if after := objects(); !slices.Equal(before, after) {
			t.Fatalf("%s left objects behind: %v", name, after)
		}
		chain[name] = &fstest.MapFile{Data: read(name)}
		if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 1 || applied[0] != name[:6] {
			t.Fatalf("%s: retry=%v err=%v", name, applied, err)
		}
		if after := objects(); len(after) <= len(before) {
			t.Fatalf("%s created nothing", name)
		}
	}

	for _, account := range []string{kept, deleted} {
		exec(`INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,balance,updated_at) VALUES ($1,now(),'coins-terms-v1',now(),20,now())`, account)
		exec(`INSERT INTO coin_installations(installation_digest,account_id,first_seen_at) VALUES (encode(sha256(convert_to($1::text,'UTF8')),'hex'),$1::uuid,now())`, account)
		exec(`INSERT INTO coin_visits(id,account_id,capture_id,station_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,review_deadline,settle_after,settled_at,release_at,closed_at)
			VALUES ($1,$1,$1,$2,'2026-12-22 12:00Z','2026-12-22','2026-12-21','NEAR',false,'CREDITED',20,now(),now(),now(),'2026-12-24 12:00Z',now())`, account, station)
		exec(`INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) VALUES ($1,1,'EARN',20,20,$1,now())`, account)
		exec(`INSERT INTO premium_coin_balances(account_id,valid_until,updated_at) VALUES ($1,now()+interval '7 days',now())`, account)
	}
	refuse := func(code, sql string) {
		t.Helper()
		var failure *pgconn.PgError
		if _, err := conn.Exec(ctx, sql); !errors.As(err, &failure) || failure.Code != code {
			t.Errorf("want %s, got %v: %s", code, err, sql)
		}
	}
	const check, unique, foreign, state = "23514", "23505", "23503", "55000"
	refuse(check, `UPDATE coin_accounts SET balance=-1`)
	refuse(check, `UPDATE coin_accounts SET left_at=joined_at-interval '1 second'`)
	refuse(check, `UPDATE coin_accounts SET left_at=joined_at, show_guardian=true`)
	refuse(check, `UPDATE coin_accounts SET suspended_at=now()`)
	refuse(check, `UPDATE coin_accounts SET suspended_until=now()`)
	refuse(check, `UPDATE coin_installations SET installation_digest='raw-identifier'`)
	refuse(check, `UPDATE coin_visits SET coins=21`)
	refuse(check, `UPDATE coin_visits SET coins=0`)
	refuse(check, `UPDATE coin_visits SET reason='rejected'`)
	refuse(check, `UPDATE coin_visits SET state='CLOSED', coins=0`)
	refuse(check, `UPDATE coin_visits SET state='PENDING', closed_at=NULL, station_id=NULL, capture_id=NULL`)
	refuse(check, `UPDATE coin_visits SET station_id=NULL`)
	refuse(check, `UPDATE coin_visits SET coin_week='2026-12-22'`)
	refuse(check, `UPDATE coin_visits SET flags='{distance}'`)
	refuse(check, `UPDATE coin_visits SET review_state='APPROVED'`)
	refuse(check, `INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,issued_at,camera_expires_at,expires_at,policy_version,presence_band)
		VALUES (gen_random_uuid(),'token',gen_random_uuid(),'c','`+station+`',now(),now()+interval '2 minutes',now()+interval '24 hours','photo-capture-community-v2','12.5')`)
	refuse(check, `INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,created_at) VALUES ('`+kept+`',2,'EARN',20,40,now())`)
	refuse(check, `INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) VALUES ('`+kept+`',2,'REDEEM',-20,0,'`+kept+`',now())`)
	refuse(unique, `INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) VALUES ('`+kept+`',2,'EARN',20,40,'`+kept+`',now())`)
	refuse(foreign, `INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) VALUES ('`+kept+`',2,'REVERSAL',-20,0,'`+deleted+`',now())`)
	refuse(state, `UPDATE coin_ledger SET coins=19`)
	refuse(state, `DELETE FROM coin_ledger`)
	refuse(state, `TRUNCATE coin_ledger`)

	exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, deleted)
	count := func(account string) (rows int) {
		if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM coin_accounts WHERE account_id=$1)+(SELECT count(*) FROM coin_installations WHERE account_id=$1)
			+(SELECT count(*) FROM coin_visits WHERE account_id=$1)+(SELECT count(*) FROM coin_ledger WHERE account_id=$1)
			+(SELECT count(*) FROM premium_coin_balances WHERE account_id=$1)`, account).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if count(kept) != 5 || count(deleted) != 0 {
		t.Fatalf("erasure: kept=%d deleted=%d", count(kept), count(deleted))
	}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 0 {
		t.Fatalf("replay=%v err=%v", applied, err)
	}
}

// B-BR-COIN-20. The version that still serves keeps deleting accounts while the
// chain is only partly applied and before the grants of the release run. Its
// login has no privilege on the new tables, also not by default.
func TestAccountDeletionWorksBetweenTheCoinsMigrations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	add := func(until string) {
		t.Helper()
		for _, name := range files {
			if _, ok := chain[name]; ok || name[:6] > until {
				continue
			}
			body, err := fs.ReadFile(dbmigrations.Files, name)
			if err != nil {
				t.Fatal(err)
			}
			chain[name] = &fstest.MapFile{Data: body}
		}
		if _, err := Apply(ctx, dsn, chain); err != nil {
			t.Fatal(err)
		}
	}
	add("000382")
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	role := pgx.Identifier{fmt.Sprintf("coins_serving_%d", time.Now().UnixNano())}.Sanitize()
	if _, err := conn.Exec(ctx, `CREATE ROLE `+role+` NOLOGIN; GRANT USAGE ON SCHEMA public TO `+role+`;
		GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO `+role+`; GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO `+role); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(context.Background(), `RESET ROLE; DROP OWNED BY `+role+`; DROP ROLE `+role); err != nil {
			t.Error(err)
		}
	}()
	for n, version := range []string{"000382", "000383", "000384", "000385"} {
		add(version)
		account := fmt.Sprintf("00000000-0000-4000-8000-00000000038%d", n)
		if _, err := conn.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES ($1::uuid,'synthetic-'||$1::text,'active')`, account); err != nil {
			t.Fatal(err)
		}
		if n > 0 { // with program data, as the new version leaves it
			if _, err := conn.Exec(ctx, `INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,updated_at) VALUES ($1,now(),'coins-terms-v1',now(),now())`, account); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec(ctx, `INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,operation_id,offer,premium_until,created_at) VALUES ($1::uuid,1,'REDEEM',-100,0,$1::uuid,'premium-7',now(),now())`, account); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := conn.Exec(ctx, `SET ROLE `+role); err != nil {
			t.Fatal(err)
		}
		_, err := conn.Exec(ctx, `UPDATE accounts SET status='deleted' WHERE id=$1`, account)
		if err != nil {
			t.Errorf("at %s the serving version cannot delete an account: %v", version, err)
		}
		// The erasure runs as the owner, and only as a trigger.
		for _, function := range []string{"coin_erase_deleted_owner()", "premium_coin_erase_deleted_owner()"} {
			var callable bool
			if err := conn.QueryRow(ctx, `SELECT COALESCE(has_function_privilege(to_regprocedure($1)::oid,'EXECUTE'),false)`, function).Scan(&callable); err != nil || callable {
				t.Errorf("at %s the login may call %s: %v", version, function, err)
			}
		}
		if _, err := conn.Exec(ctx, `RESET ROLE`); err != nil {
			t.Fatal(err)
		}
		if n > 0 && err == nil {
			var left int
			if err := conn.QueryRow(ctx, `SELECT count(*) FROM coin_accounts WHERE account_id=$1`, account).Scan(&left); err != nil || left != 0 {
				t.Errorf("at %s the program data stays: %d %v", version, left, err)
			}
		}
	}
}
