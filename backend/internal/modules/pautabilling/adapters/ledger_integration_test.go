//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use a new local database so the migration failure test never mutates
// another package's fixtures.
func migratedDB(t *testing.T) *pgxpool.Pool {
	return recoveredDB(t, "000360_pauta_billing.sql", "pauta_checkouts")
}

func recoveredDB(t *testing.T, stop, relation string) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	raw := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("disposable PostGIS URL required")
	}
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatal("disposable database unavailable")
	}
	name := fmt.Sprintf("pauta_test_%d", time.Now().UnixNano())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(c)
		if _, err := admin.Exec(c, "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u.Path = "/" + name
	files := fstest.MapFS{}
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n > stop {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, n)
		if err != nil {
			t.Fatal(err)
		}
		if n == stop {
			data = append(data, []byte("\nSELECT 1/0;")...)
		}
		files[n] = &fstest.MapFile{Data: data}
	}
	if _, err = migrate.Apply(ctx, u.String(), files); err == nil {
		t.Fatal("partial migration succeeded")
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var ok bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass($1) IS NULL AND postgis_version() IS NOT NULL", relation).Scan(&ok); err != nil || !ok {
		t.Fatalf("rollback/PostGIS check %v %v", ok, err)
	}
	if _, err = migrate.Apply(ctx, u.String(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	if versions, err := migrate.Apply(ctx, u.String(), migrations.Files); err != nil || len(versions) != 0 {
		t.Fatal(versions, err)
	}
	return pool
}

type commissions struct{ fail bool }

func (c *commissions) Capture(ctx context.Context, tx pgx.Tx, owner, checkout, code, cookie string) error {
	_, err := tx.Exec(ctx, "INSERT INTO test_commissions VALUES ($1,'capture',0)", checkout)
	return err
}

func (c *commissions) VerifyPending(_ context.Context, _ pgx.Tx, _, _, code string) error {
	if code != "start" {
		return ErrConflict
	}
	return nil
}

func (c *commissions) Settle(ctx context.Context, tx pgx.Tx, owner, checkout, invoice string, gross int64) error {
	_, err := tx.Exec(ctx, "INSERT INTO test_commissions VALUES ($1,'paid',$2)", invoice, gross)
	if c.fail {
		return ErrUnavailable
	}
	return err
}

func (c *commissions) Reverse(ctx context.Context, tx pgx.Tx, invoice string, refund int64) error {
	_, err := tx.Exec(ctx, "INSERT INTO test_commissions VALUES ($1,'reversed',$2)", invoice, refund)
	return err
}

const testScope = `"metadata":{"app":"abastevo","abastevo_billing_scope":"pauta"}`

func completion(reference string) string {
	return fmt.Sprintf(`{"object":"checkout.session","id":"cs_test_buy","payment_status":"paid","mode":"subscription","livemode":false,"status":"complete","customer":"cus_buy","invoice":"in_start","amount_total":4990,"currency":"brl","subscription":"sub_buy","payment_link":"plink_month","client_reference_id":%q,"payment_method_types":["card"],%s}`, reference, testScope)
}

func sub(state string, cancel bool) string {
	return fmt.Sprintf(`{"object":"subscription","id":"sub_buy","livemode":false,"customer":"cus_buy","status":%q,"currency":"brl","collection_method":"charge_automatically","cancel_at_period_end":%t,"items":{"has_more":false,"data":[{"quantity":1,"price":{"id":"price_month","currency":"brl","unit_amount":4990,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}}]},%s}`, state, cancel, testScope)
}

func invoice(suffix string, start, end int64) string {
	reason := "subscription_cycle"
	if suffix == "start" {
		reason = "subscription_create"
	}
	return fmt.Sprintf(`{"object":"invoice","id":"in_%s","customer":"cus_buy","livemode":false,"billing_reason":%q,"status":"paid","collection_method":"charge_automatically","amount_due":4990,"amount_paid":4990,"amount_remaining":0,"currency":"brl","status_transitions":{"paid_at":%d},"parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_buy",%s}},"lines":{"has_more":false,"data":[{"amount":4990,"currency":"brl","quantity":1,"period":{"start":%d,"end":%d},"parent":{"type":"subscription_item_details","subscription_item_details":{"proration":false,"subscription":"sub_buy"}},"pricing":{"price_details":{"price":"price_month"}}}]}}`, suffix, reason, start, testScope, start, end)
}

func payment(suffix string) string {
	return fmt.Sprintf(`{"object":"invoice_payment","id":"inpay_%[1]s","invoice":"in_%[1]s","is_default":true,"amount_paid":4990,"currency":"brl","status":"paid","livemode":false,"payment":{"type":"payment_intent","payment_intent":"pi_%[1]s"}}`, suffix)
}

func refund(suffix string, total int) string {
	return fmt.Sprintf(`{"object":"charge","currency":"brl","amount":4990,"livemode":false,"amount_refunded":%d,"payment_intent":"pi_%s"}`, total, suffix)
}

func dispute(state string) string {
	return fmt.Sprintf(`{"object":"dispute","currency":"brl","status":%q,"livemode":false,"payment_intent":"pi_renew"}`, state)
}

func TestPaymentLinkLedger(t *testing.T) {
	ctx := t.Context()
	pool := migratedDB(t)
	const buyer = "f45b0071-688f-48ce-8661-2356d4e09742"
	const other = "b7d91d88-58d6-44d7-ac6f-fba354091463"
	if _, err := pool.Exec(ctx, "CREATE TABLE test_commissions (ref text, kind text, amount bigint)"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'first','active'),($2,'second','active')", buyer, other); err != nil {
		t.Fatal(err)
	}
	cfg := sampleConfig()
	affiliate := &commissions{}
	s, err := New(pool, cfg, affiliate)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	links := make([]string, 10)
	for i := range links {
		wg.Go(func() {
			link, err := s.Checkout(ctx, buyer, "start", "")
			if err != nil {
				t.Error(err)
			}
			links[i] = link
		})
	}
	wg.Wait()
	for _, link := range links {
		if link != links[0] || !strings.HasPrefix(link, cfg.PaymentLinkURL+"?client_reference_id=pauta_") {
			t.Fatal("concurrent checkout rotated")
		}
	}
	if _, err = s.Checkout(ctx, buyer, "other", ""); !errors.Is(err, ErrConflict) {
		t.Fatal("changed code")
	}
	u, _ := url.Parse(links[0])
	order := u.Query().Get("client_reference_id")
	verify := func(state string, active bool) {
		t.Helper()
		v, err := s.Status(ctx, buyer)
		if err != nil || v.State != state || v.Active != active {
			t.Fatalf("status %+v err=%v want %s %v", v, err, state, active)
		}
	}
	verify("pending", false)
	now := time.Now().Unix() - 120
	send := func(id, kind, obj string, at int64, want int) {
		t.Helper()
		if got := deliver(s, sampleEvent(id, kind, obj, at), cfg.WebhookSecret, time.Now()); got != want {
			t.Errorf("%s: %d want %d", id, got, want)
		}
	}
	// Signed cross-product traffic and invalid sales cannot bind this order.
	send("foreign", "checkout.session.completed", strings.ReplaceAll(completion(order), "abastevo", "other"), now, 200)
	send("wrong_amount", "checkout.session.completed", strings.ReplaceAll(completion(order), "4990", "4900"), now, 400)
	send("wrong_link", "checkout.session.completed", strings.ReplaceAll(completion(order), "plink_month", "plink_annual"), now, 400)
	bare := strings.TrimPrefix(order, "pauta_")
	if _, err := uuid(bare); err != nil {
		t.Fatal("reserved order ID is invalid")
	}
	missing := strings.NewReplacer("cs_test_buy", "cs_test_bare", "in_start", "in_bare", "sub_buy", "sub_bare").Replace(completion(bare))
	send("bare", "checkout.session.completed", missing, now, 409)
	verify("pending", false)
	missingCases, err := ListCases(ctx, pool, "")
	if err != nil || len(missingCases) != 1 || missingCases[0].Reason != "MISSING_REFERENCE" {
		t.Fatal("bare checkout was not quarantined")
	}
	unknown := strings.Replace(completion("pauta_"+other), "cs_test_buy", "cs_test_unknown", 1)
	send("unknown", "checkout.session.completed", unknown, now, 409)
	send("rewrite", "checkout.session.completed", strings.Replace(unknown, "pauta_"+other, order, 1), now, 409)
	send("wrong_price", "invoice.paid", strings.ReplaceAll(invoice("start", now-800, now-500), "price_month", "price_other"), now, 400)
	send("offline", "invoice.paid", strings.ReplaceAll(invoice("start", now-800, now-500), `"amount_paid":4990`, `"amount_paid":4990,"amount_paid_off_stripe":4990`), now, 400)
	verify("pending", false)
	// Refund arrives before payment, checkout and invoice. No transient grant.
	send("first_refund", "charge.refunded", refund("start", 4990), now, 200)
	send("first_card", "invoice_payment.paid", payment("start"), now, 200)
	send("first_contract", "customer.subscription.created", sub("active", false), now, 200)
	send("first_invoice", "invoice.paid", invoice("start", now-800, now+20), now, 200)
	affiliate.fail = true
	send("cs", "checkout.session.completed", completion(order), now, 503)
	verify("pending", false)
	affiliate.fail = false
	for range 12 {
		wg.Go(func() { send("cs", "checkout.session.completed", completion(order), now, 200) })
	}
	wg.Wait()
	verify("processing", false)
	send("cs", "checkout.session.completed", strings.ReplaceAll(completion(order), "cs_test_buy", "cs_test_altered"), now, 409)
	send("duplicate_purchase", "checkout.session.completed", strings.ReplaceAll(completion(order), "cs_test_buy", "cs_test_again"), now, 409)
	send("new_invoice", "invoice.paid", invoice("renew", now+20, now+10000), now+20, 200)
	verify("processing", false)
	send("new_card", "invoice_payment.paid", payment("renew"), now+20, 200)
	verify("active", true)
	duplicate := strings.NewReplacer("cs_test_buy", "cs_test_second", "in_start", "in_second", "sub_buy", "sub_second", "cus_buy", "cus_second").Replace(completion(order))
	send("extra_charge", "checkout.session.completed", duplicate, now+20, 409)
	cases, err := ListCases(ctx, pool, "")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, v := range cases {
		if v.Reason == "DUPLICATE_PURCHASE" {
			state, err := MatchCase(ctx, pool, v.ID, "cs_test_second")
			found = err == nil && state == "OPEN"
		}
	}
	if !found {
		t.Fatal("duplicate subscription was not quarantined")
	}
	verify("active", true)
	if _, err = s.Checkout(ctx, buyer, "", ""); !errors.Is(err, ErrConflict) {
		t.Fatal("second purchase")
	}
	if v, err := s.Status(ctx, other); err != nil || v.Active || v.CanManage {
		t.Fatal("cross-account")
	}
	if _, err = s.Portal(ctx, other); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign portal")
	}
	if err = s.Close(ctx, buyer); !errors.Is(err, ErrConflict) {
		t.Fatal("unresolved renewal")
	}
	send("dispute", "charge.dispute.created", dispute("needs_response"), now+21, 200)
	verify("reversed", false)
	send("won", "charge.dispute.closed", dispute("won"), now+22, 200)
	send("late", "charge.dispute.created", dispute("needs_response"), now+21, 200)
	verify("active", true)
	send("cancelled", "customer.subscription.updated", sub("active", true), now+24, 200)
	send("old", "customer.subscription.updated", sub("active", false), now+23, 200)
	if err = s.Close(ctx, buyer); err != nil {
		t.Fatal("cancellation not acknowledged")
	}
	send("ended", "customer.subscription.deleted", sub("canceled", false), now+25, 200)
	verify("cancelled", true)
	s.cfg.Sales = false
	if _, err = s.Checkout(ctx, other, "", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatal("disabled sales")
	}
	if link, err := s.Portal(ctx, buyer); err != nil || link != cfg.PortalURL {
		t.Fatal("lost portal")
	}
	send("partial", "charge.refunded", refund("renew", 150), now+27, 200)
	verify("cancelled", true)
	send("full", "charge.refunded", refund("renew", 4990), now+28, 200)
	send("old_partial", "charge.refunded", refund("renew", 150), now+27, 200)
	verify("cancelled", false)
	var captures, paid, rev int
	if err = pool.QueryRow(ctx, "SELECT count(*) FILTER(WHERE kind='capture'),count(*) FILTER(WHERE kind='paid' AND amount=4990),count(*) FILTER(WHERE kind='reversed' AND amount=4990) FROM test_commissions").Scan(&captures, &paid, &rev); err != nil || captures != 1 || paid != 2 || rev != 3 {
		t.Fatalf("commissions %d %d %d %v", captures, paid, rev, err)
	}
	s.cfg.Sales = true
	if next, err := s.Checkout(ctx, buyer, "", ""); err != nil || next == links[0] {
		t.Fatal("new subscription after paid term")
	}
	send("stale", "checkout.session.completed", completion(order), now, 409)
	old, err := s.Checkout(ctx, other, "", "")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", other); err != nil {
		t.Fatal(err)
	}
	stale := strings.NewReplacer("cs_test_buy", "cs_test_other", "in_start", "in_other", "sub_buy", "sub_other").Replace(completion(parsed.Query().Get("client_reference_id")))
	send("stale_owner", "checkout.session.completed", stale, now, 409)
	verify("pending", false)
	if _, err = pool.Exec(ctx, "UPDATE accounts SET status='suspended' WHERE id=$1", buyer); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Status(ctx, buyer); err == nil {
		t.Fatal("suspended account")
	}
}

// Stripe may finish Checkout before the paid invoice or payment-intent
// mapping is visible. The browser and a signed completion are insufficient.
func TestFirstPurchaseAndRenewalFailure(t *testing.T) {
	ctx := t.Context()
	pool := migratedDB(t)
	const owner = "0bd29048-1b1c-4a49-9083-d728413a5a30"
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'buyer','active')", owner); err != nil {
		t.Fatal(err)
	}
	cfg := sampleConfig()
	s, err := New(pool, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := s.Checkout(ctx, owner, "", "")
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(checkout)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix() - 60
	send := func(id, kind, object string, stamp int64) {
		t.Helper()
		if got := deliver(s, sampleEvent(id, kind, object, stamp), cfg.WebhookSecret, time.Now()); got != 200 {
			t.Fatalf("%s HTTP %d", id, got)
		}
	}
	read := func(state string, active bool) Status {
		t.Helper()
		v, err := s.Status(ctx, owner)
		if err != nil || v.State != state || v.Active != active {
			t.Fatalf("%+v %v want state=%s active=%v", v, err, state, active)
		}
		return v
	}
	send("bound", "checkout.session.completed", completion(link.Query().Get("client_reference_id")), now)
	read("processing", false)
	send("before_contract", "invoice.payment_failed", strings.ReplaceAll(invoice("start", now, now+30*86400), `"status":"paid"`, `"status":"open"`), now)
	send("paid", "invoice.paid", invoice("start", now, now+30*86400), now)
	read("processing", false)
	send("unrelated", "invoice_payment.paid", payment("elsewhere"), now)
	send("underpaid", "invoice_payment.paid", strings.Replace(payment("start"), "4990", "4989", 1), now)
	read("processing", false)
	send("default", "invoice_payment.paid", payment("start"), now)
	read("processing", false)
	send("setup", "customer.subscription.created", sub("active", false), now)
	term := read("active", true)
	if term.Start.Unix() != now || term.End.Unix() != now+30*86400 || !term.CanManage {
		t.Fatal("wrong first term")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.LockedStatus(ctx, tx, owner)
	if err != nil || v != term {
		t.Fatal("transactional check differed")
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rejected := strings.NewReplacer(`"status":"paid"`, `"status":"open"`, `"amount_paid":4990`, `"amount_paid":0`, `"amount_remaining":0`, `"amount_remaining":4990`).Replace(invoice("failed", now+30*86400, now+60*86400))
	send("failed", "invoice.payment_failed", rejected, now+2)
	if next := read("past_due", true); !next.End.Equal(term.End) {
		t.Fatal("failed renewal widened access")
	}
	send("recovered", "customer.subscription.updated", sub("active", false), now+5)
	send("delayed_failure", "invoice.payment_failed", rejected, now+3)
	read("active", true)
	send("partial", "charge.refunded", refund("start", 500), now+6)
	read("active", true)
	send("refund", "charge.refunded", refund("start", 4990), now+7)
	read("reversed", false)
	send("retry_paid", "invoice.paid", invoice("start", now, now+30*86400), now)
	read("reversed", false)
}

// A copied link without its reference can really charge a card. Keep that
// payment isolated and actionable until both provider remedies are present.
func TestMissingReferenceRequiresSignedRefundAndCancellation(t *testing.T) {
	ctx := t.Context()
	pool := recoveredDB(t, "000363_pauta_link_exceptions.sql", "pauta_link_exceptions")
	cfg := sampleConfig()
	s, err := New(pool, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix() - 60
	send := func(id, kind, obj string, want int) {
		t.Helper()
		if got := deliver(s, sampleEvent(id, kind, obj, now), cfg.WebhookSecret, time.Now()); got != want {
			t.Fatalf("%s got %d want %d", id, got, want)
		}
	}
	missing := strings.ReplaceAll(completion(""), `"client_reference_id":""`, `"client_reference_id":null`)
	report := func(want int) {
		t.Helper()
		cases, err := ListCases(ctx, pool, "")
		if err != nil || len(cases) != want {
			t.Fatalf("cases: %d want %d: %v", len(cases), want, err)
		}
	}
	send("missing", "checkout.session.completed", missing, 409)
	send("missing", "checkout.session.completed", missing, 409)
	report(1)
	cases, _ := ListCases(ctx, pool, "")
	if cases[0].Reason != "MISSING_REFERENCE" || cases[0].Live {
		t.Fatal("incorrect reason or mode")
	}
	if _, err := MatchCase(ctx, pool, cases[0].ID, "cs_test_wrong"); err == nil {
		t.Fatal("wrong session matched")
	}
	if state, err := MatchCase(ctx, pool, cases[0].ID, "cs_test_buy"); err != nil || state != "OPEN" {
		t.Fatal(state, err)
	}
	send("contract", "customer.subscription.created", sub("active", false), 200)
	send("paid", "invoice.paid", invoice("start", now, now+30*86400), 200)
	send("pi", "invoice_payment.paid", payment("start"), 200)
	send("deleted", "customer.subscription.deleted", sub("canceled", false), 200)
	send("partial", "charge.refunded", refund("start", 100), 200)
	report(1)
	send("missing", "checkout.session.completed", missing, 409)
	send("full", "charge.refunded", refund("start", 4990), 200)
	report(0)
	send("missing", "checkout.session.completed", missing, 200)
	if state, err := MatchCase(ctx, pool, cases[0].ID, "cs_test_buy"); err != nil || state != "REVERSED" {
		t.Fatal(state, err)
	}
	var n int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM pauta_paid_terms").Scan(&n); err != nil || n != 0 {
		t.Fatalf("unexpected credit: %d", n)
	}
}
