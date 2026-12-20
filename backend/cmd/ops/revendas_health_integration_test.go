//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

func TestRevendasHealthRuntimeCountsOnly(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	dsn, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	dsn.User = url.UserPassword(role, secret)
	t.Setenv("ANPFUEL_ENV", "development")
	t.Setenv("ANPFUEL_DATABASE_URL", dsn.String())
	exec := func(q string) {
		t.Helper()
		if _, err := f.Admin.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	read := func() error {
		out.Reset()
		return runRevendas([]string{"health", "--operator", "op-test"}, func(string) string { return "" }, strings.NewReader(""), &out)
	}
	check := func(pending, renewals, exceptions int64) {
		t.Helper()
		if err := read(); err != nil {
			t.Fatal(err)
		}
		var got map[string]int64
		want := map[string]int64{"unmatched_paid_invoices_over_30m": pending, "deleted_account_renewals": renewals, "link_exceptions_total": exceptions}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || !maps.Equal(got, want) {
			t.Fatalf("expected counts %v, got %v (%v)", want, got, err)
		}
	}
	check(0, 0, 0)
	exec(`
 INSERT INTO accounts(id,alias,status) VALUES ('00000000-0000-4000-8000-000000000091','synthetic-owner','active');
 INSERT INTO revendas_checkouts(id,account_id,live,price,payment_link,session_digest,customer_digest,subscription_digest,initial_invoice_digest)
 VALUES ('00000000-0000-4000-8000-000000000092','00000000-0000-4000-8000-000000000091',true,'synthetic-price','synthetic-link','session','customer','sub','invoice');
 INSERT INTO revendas_contracts(subscription_digest,customer_digest,price,state,cancelling,observed,precedence)
 VALUES ('sub','customer','synthetic-price','active',false,1,1);
 INSERT INTO revendas_invoices(invoice_digest,subscription_digest,customer_digest,price,initial,starts_at,ends_at,paid_at)
 VALUES ('invoice','sub','customer','synthetic-price',true,now()-interval '5 days',now()+interval '1 day',now()-interval '5 days'),
        ('stale','unbound','customer','synthetic-price',true,now(),now()+interval '10 days',now()-interval '31 minutes'),
        ('fresh','new','customer','synthetic-price',true,now(),now()+interval '10 days',now()-interval '29 minutes');
 INSERT INTO revendas_intents(intent_digest,invoice_digest) VALUES ('first','invoice');
 INSERT INTO revendas_paid_terms(invoice_digest,checkout_id,intent_digest,amount,refunded)
 VALUES ('invoice','00000000-0000-4000-8000-000000000092','first',7990,0);
 INSERT INTO revendas_stripe_events(event_digest,payload_digest) VALUES (repeat('e',32)::bytea,repeat('p',32)::bytea);
 INSERT INTO revendas_link_exceptions(live,reason,session_digest,subscription_digest,customer_digest,invoice_digest,event_digest,occurred_at)
 VALUES (true,'MISSING_REFERENCE',repeat('a',32)::bytea,repeat('b',32)::bytea,repeat('c',32)::bytea,repeat('d',32)::bytea,repeat('e',32)::bytea,now());`)
	check(1, 0, 1)
	exec(`INSERT INTO revendas_intents(intent_digest,invoice_digest) VALUES ('other','stale');
 INSERT INTO revendas_reversals(intent_digest,refunded) VALUES ('other',7989);
 UPDATE revendas_contracts SET cancelling=true;
 UPDATE accounts SET status='deleted' WHERE alias='synthetic-owner'`)
	check(1, 0, 1)
	// A parallel webhook transaction must not leak partial counters.
	ctx := t.Context()
	tx, err := f.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "UPDATE revendas_reversals SET refunded=7990; UPDATE revendas_contracts SET cancelling=false"); err != nil {
		t.Fatal(err)
	}
	check(1, 0, 1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	check(0, 1, 1)
	exec("UPDATE revendas_reversals SET disputed=true; UPDATE revendas_contracts SET state='past_due'")
	check(1, 1, 1)
	exec("UPDATE revendas_contracts SET state='cancelled'")
	check(1, 0, 1)
	exec("UPDATE revendas_contracts SET state='active',customer_digest='other'")
	check(1, 0, 1)
	exec("UPDATE revendas_contracts SET customer_digest='customer'; UPDATE revendas_checkouts SET live=false")
	check(1, 0, 1)
	exec("UPDATE revendas_checkouts SET live=true,archived=true")
	check(1, 0, 1)
	exec("REVOKE SELECT ON revendas_invoices FROM " + pgx.Identifier{role}.Sanitize())
	if err := read(); err == nil || err.Error() != "revendas health unavailable" || out.Len() != 0 {
		t.Fatal("failed read must not disclose details or print a healthy result")
	}
}
