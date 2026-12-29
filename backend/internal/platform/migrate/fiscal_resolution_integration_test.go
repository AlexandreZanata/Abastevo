//go:build integration

package migrate

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B-BR-FIS-110/111. A failed 620 upgrade keeps the populated inbox and its
// original constraints. The retry adds the expiry and one empty, forced-RLS
// table that inherits no privilege from the owner's default ACL.
func checkCheckoutResolution(t *testing.T, ctx context.Context, conn *pgx.Conn, org, other, member, role string,
	upgrade func(string, func(), ...string)) {
	t.Helper()
	const checkout = "00000000-0000-4000-8000-000000000621"
	const operation = "00000000-0000-4000-8000-000000000622"
	const again = "00000000-0000-4000-8000-000000000623"
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(code, sql string, args ...any) {
		t.Helper()
		_, err := conn.Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code {
			t.Fatalf("expected SQLSTATE %s, got %v", code, err)
		}
	}
	yes := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := conn.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("expected true for %s, got %v (%v)", sql, ok, err)
		}
	}
	const event = `INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,session_digest,
		subscription_digest,customer_digest,invoice_digest,intent_digest,charge_digest,dispute_digest,plan,status,
		created_unix,start_unix,end_unix,paid_unix,amount,refunded,valid,initial,cancelling,disputed,link_digest)
		VALUES(repeat($1,64),decode(repeat($1,64),'hex'),$2,'',repeat('a',64),'','','','','','','','',1,0,0,0,0,0,false,false,false,false,$3)`
	const link = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	run(event, "1", "checkout.session.completed", link)
	run(event, "2", "charge.refunded", "")
	const rows = `SELECT jsonb_agg(to_jsonb(e) ORDER BY event_digest)::text FROM fiscal_stripe_events e`
	var before string
	if err := conn.QueryRow(ctx, rows).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{checkout, operation, again} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES($1,$2,$3,'fiscal.checkout.resolved','fiscal.checkout',$2,repeat('b',64))`, org, id, member)
	}
	run(`INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce,link_digest,link_url_digest)
		VALUES($1,$2,$3,'STARTER',repeat('c',64),decode(repeat('c',64),'hex'),repeat('b',64),repeat('d',64))`, org, checkout, member)
	run("ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO " + role)
	unchanged := func() {
		t.Helper()
		yes("SELECT ("+rows+")=$1", before)
		refused("23514", event, "3", "checkout.session.expired", "")
	}
	unchanged()
	upgrade("000620_fiscal_checkout_resolution.sql", unchanged, "fiscal_checkout_resolutions")
	yes("SELECT ("+rows+")=$1", before)
	yes(`SELECT relrowsecurity AND relforcerowsecurity AND relacl IS NOT NULL
		AND NOT EXISTS (SELECT FROM aclexplode(relacl) a WHERE a.grantee<>relowner)
		FROM pg_class WHERE oid='fiscal_checkout_resolutions'::regclass`)
	yes(`SELECT count(*)=2 AND bool_or(polcmd='r') AND bool_or(polcmd='a')
		FROM pg_policy WHERE polrelid='fiscal_checkout_resolutions'::regclass`)
	yes(`SELECT count(*)=0 FROM pg_constraint WHERE conrelid='fiscal_stripe_events'::regclass AND NOT convalidated`)
	run("ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM " + role)

	run(event, "3", "checkout.session.expired", link)
	refused("23514", event, "4", "invoice.paid", link)
	refused("23514", event, "4", "checkout.session.expired", "short")
	refused("23514", event, "4", "checkout.session.unknown", "")
	const resolve = `INSERT INTO fiscal_checkout_resolutions(org_id,checkout_id,operation_id,reason) VALUES($1,$2,$3,$4)`
	refused("23514", resolve, org, checkout, operation, "OTHER")
	refused("23514", resolve, org, checkout, checkout, "link.unused")
	refused("23503", resolve, org, again, operation, "link.unused")
	refused("23503", resolve, org, checkout, "00000000-0000-4000-8000-000000000629", "link.unused")
	run(resolve, org, checkout, operation, "link.unused")
	refused("23505", resolve, org, checkout, again, "session.expired")

	// The serving role can read and append inside its own company only.
	run("GRANT SELECT, INSERT ON fiscal_checkout_resolutions TO " + role)
	run("SET ROLE " + role)
	yes("SELECT count(*)=1 FROM fiscal_checkout_resolutions")
	refused("42501", "UPDATE fiscal_checkout_resolutions SET reason='session.expired'")
	refused("42501", "DELETE FROM fiscal_checkout_resolutions")
	run("SELECT set_config('anpfuel.org_id',$1,false)", other)
	yes("SELECT count(*)=0 FROM fiscal_checkout_resolutions")
	refused("42501", resolve, org, checkout, again, "link.unused")
	run("RESET ROLE")
	run("SELECT set_config('anpfuel.org_id',$1,false)", org)
	run("DELETE FROM fiscal_checkout_resolutions")
	run("DELETE FROM fiscal_checkouts WHERE operation_id=$1", checkout)
	run("DELETE FROM fiscal_stripe_events")
}
