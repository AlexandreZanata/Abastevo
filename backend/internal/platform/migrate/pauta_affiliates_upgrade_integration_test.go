//go:build integration

package migrate

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

// A failed 000361 must leave checkout history intact. Reapplying must not
// invent an attribution, affiliate or credit for any existing purchase.
func TestPautaAffiliateMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const name = "000361_pauta_affiliates.sql"
	chain := fstest.MapFS{}
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file >= name {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		chain[file] = &fstest.MapFile{Data: raw}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	const account = "00000000-0000-4000-8000-000000000361"
	if _, err := conn.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'test-361','active')", account); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO pauta_checkouts (id,account_id,live,price,payment_link) VALUES (gen_random_uuid(),$1,false,'test','synthetic')`, account); err != nil {
		t.Fatal(err)
	}
	body, err := fs.ReadFile(migrations.Files, name)
	if err != nil {
		t.Fatal(err)
	}
	chain[name] = &fstest.MapFile{Data: append(append([]byte{}, body...), []byte("\nSELECT 1/0;")...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("failure was accepted")
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('pauta_affiliates') IS NULL AND to_regclass('pauta_affiliate_credits') IS NULL`).Scan(&ok); err != nil || !ok {
		t.Fatalf("failed migration left tables: %v", err)
	}
	chain[name] = &fstest.MapFile{Data: body}
	if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != 1 || ids[0] != "000361" {
		t.Fatalf("retry %v %v", ids, err)
	}
	if ids, err := Apply(ctx, dsn, chain); err != nil || len(ids) != 0 {
		t.Fatalf("replay %v %v", ids, err)
	}
	if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM pauta_checkouts)=1 AND NOT EXISTS(SELECT 1 FROM pauta_affiliates) AND NOT EXISTS(SELECT 1 FROM pauta_affiliate_attributions) AND NOT EXISTS(SELECT 1 FROM pauta_affiliate_credits)`).Scan(&ok); err != nil || !ok {
		t.Fatalf("history changed: %v", err)
	}
}
