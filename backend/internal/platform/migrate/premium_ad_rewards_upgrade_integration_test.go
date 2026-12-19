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

// 000322 (B-BR-ADS-10) adds the rewarded-ad tables and their erasure
// trigger. A failed upgrade must leave no table or trigger behind, a retry
// must apply cleanly over existing accounts, and the trigger must erase only
// the deleted account's rows.
func TestPremiumAdRewardsMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const upgrade = "000322_premium_ad_rewards.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name >= upgrade {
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
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	const kept, deleted = "00000000-0000-4000-8000-000000000321", "00000000-0000-4000-8000-000000000322"
	if _, err := conn.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-kept','active'),($2,'synthetic-deleted','active')`, kept, deleted); err != nil {
		t.Fatal(err)
	}
	exists := func() bool {
		var present bool
		if err := conn.QueryRow(ctx, `SELECT to_regclass('premium_ad_tickets') IS NOT NULL OR to_regclass('premium_ad_balances') IS NOT NULL
			OR EXISTS (SELECT 1 FROM pg_trigger WHERE tgname='premium_ad_rewards_erasure')`).Scan(&present); err != nil {
			t.Fatal(err)
		}
		return present
	}
	body, err := fs.ReadFile(dbmigrations.Files, upgrade)
	if err != nil {
		t.Fatal(err)
	}
	chain[upgrade] = &fstest.MapFile{Data: append(append([]byte{}, body...), []byte("\nSELECT 1 / 0;\n")...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("injected failure committed")
	}
	if exists() {
		t.Fatal("failed upgrade left ad-reward objects behind")
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	applied, err := Apply(ctx, dsn, chain)
	if err != nil || len(applied) != 1 || applied[0] != "000322" {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	if !exists() {
		t.Fatal("retry did not create the ad-reward objects")
	}
	for _, account := range []string{kept, deleted} {
		if _, err := conn.Exec(ctx, `INSERT INTO premium_ad_tickets(id,account_id,operation_id,issued_at,expires_at,state,transaction_digest,settled_at,credited_day,credited_minutes)
			VALUES (gen_random_uuid(),$1::uuid,gen_random_uuid(),now(),now()+interval '30 minutes','credited',encode(sha256(convert_to($1::text,'UTF8')),'hex'),now(),current_date,360)`, account); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `INSERT INTO premium_ad_balances(account_id,valid_until,updated_at) VALUES ($1,now()+interval '6 hours',now())`, account); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{
		`UPDATE premium_ad_tickets SET credited_minutes=0`,
		`UPDATE premium_ad_tickets SET credited_minutes=1441`,
		`UPDATE premium_ad_tickets SET state='open'`,
		`UPDATE premium_ad_tickets SET transaction_digest='NOT-HEX'`,
		`UPDATE premium_ad_tickets SET expires_at=issued_at`,
		`UPDATE premium_ad_tickets SET state='refused'`,
	} {
		if _, err := conn.Exec(ctx, invalid); err == nil {
			t.Fatalf("invalid ticket accepted: %s", invalid)
		}
	}
	if _, err := conn.Exec(ctx, `UPDATE accounts SET status='deleted' WHERE id=$1`, deleted); err != nil {
		t.Fatal(err)
	}
	var keptRows, deletedRows int
	if err := conn.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM premium_ad_tickets WHERE account_id=$1)+(SELECT count(*) FROM premium_ad_balances WHERE account_id=$1),
		(SELECT count(*) FROM premium_ad_tickets WHERE account_id=$2)+(SELECT count(*) FROM premium_ad_balances WHERE account_id=$2)`, kept, deleted).Scan(&keptRows, &deletedRows); err != nil {
		t.Fatal(err)
	}
	if keptRows != 2 || deletedRows != 0 {
		t.Fatalf("erasure trigger: kept=%d deleted=%d", keptRows, deletedRows)
	}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 0 {
		t.Fatalf("replay=%v err=%v", applied, err)
	}
}
