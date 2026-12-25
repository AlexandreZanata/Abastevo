//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

const (
	billingScope  = `"metadata":{"app":"abastevo","abastevo_billing_scope":"commercial_api"}`
	billingSecret = "whsec_test_secret_1234567890"
)

func testBilling(t *testing.T, pool *pgxpool.Pool, cache *AuthCache, now time.Time) *BillingService {
	t.Helper()
	offers := map[string]BillingOffer{}
	for _, code := range []string{domain.PlanStarter, domain.PlanBusiness, domain.PlanScale} {
		plan, err := domain.LookupPlan(code)
		if err != nil {
			t.Fatal(err)
		}
		offers[code] = BillingOffer{PlanCode: code, PriceCentavos: plan.PriceCentavos, PriceID: "price_" + code, PaymentLinkID: "plink_" + code, PaymentLinkURL: "https://buy.stripe.com/test_" + code}
	}
	billing, err := NewBillingService(pool, BillingConfig{Sales: true, WebhookSecret: billingSecret, PortalURL: "https://billing.stripe.com/p/login/test_portal", Offers: offers}, cache)
	if err != nil {
		t.Fatal(err)
	}
	billing.now = func() time.Time { return now }
	return billing
}

// purchase is one customer's checkout with every signed fact Stripe sends.
type purchase struct {
	t         *testing.T
	billing   *BillingService
	now       time.Time
	id        string
	workspace string
	account   string
	reference string
	sent      int
}

func newPurchase(t *testing.T, store *Store, billing *BillingService, now time.Time, id string) *purchase {
	t.Helper()
	account := seedAccount(t, store.Pool)
	ws, err := store.CreateWorkspace(t.Context(), account, "Cliente "+id, "", "erp", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}
	p := &purchase{t: t, billing: billing, now: now, id: id, workspace: ws.ID, account: account}
	p.reference = p.checkout(domain.PlanStarter)
	return p
}

func (p *purchase) checkout(plan string) string {
	p.t.Helper()
	link, err := p.billing.Checkout(p.t.Context(), p.workspace, p.account, plan)
	if err != nil {
		p.t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		p.t.Fatal(err)
	}
	return u.Query().Get("client_reference_id")
}

func (p *purchase) send(typ, object string) int { return p.sendAt(typ, object, p.now) }

func (p *purchase) sendAt(typ, object string, at time.Time) int {
	p.t.Helper()
	p.sent++
	payload := fmt.Appendf(nil, `{"id":"evt_%s%d","object":"event","api_version":%q,"type":%q,"livemode":false,"created":%d,"data":{"object":%s}}`,
		p.id, p.sent, stripe.APIVersion, typ, at.Unix(), object)
	return p.deliver(payload)
}

func (p *purchase) deliver(payload []byte) int {
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: billingSecret, Timestamp: p.now})
	r := httptest.NewRequest(http.MethodPost, "/v1/developer/billing/webhook", bytes.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Stripe-Signature", signed.Header)
	w := httptest.NewRecorder()
	p.billing.Webhook(w, r)
	return w.Code
}

// sessionObject is the completed checkout Stripe sends for the Starter link of
// this purchase. with replaces fields of it.
func (p *purchase) sessionObject(with map[string]any) string {
	p.t.Helper()
	object := map[string]any{
		"object": "checkout.session", "id": "cs_" + p.id, "customer": "cus_" + p.id, "subscription": "sub_" + p.id, "invoice": "in_" + p.id,
		"client_reference_id": p.reference, "livemode": false, "mode": "subscription", "status": "complete", "payment_status": "paid",
		"currency": "brl", "amount_total": 9990, "payment_link": "plink_starter", "payment_method_types": []string{"card"},
		"metadata": map[string]string{"app": "abastevo", "abastevo_billing_scope": "commercial_api"},
	}
	maps.Copy(object, with)
	raw, err := json.Marshal(object)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(raw)
}

func (p *purchase) session() int {
	return p.send("checkout.session.completed", p.sessionObject(nil))
}

func (p *purchase) contract() int {
	return p.subscription("customer.subscription.created", "active", false, p.now)
}

func (p *purchase) subscription(typ, status string, cancelling bool, at time.Time) int {
	return p.sendAt(typ, fmt.Sprintf(`{"object":"subscription","id":"sub_%[1]s","customer":"cus_%[1]s","status":%[2]q,"cancel_at_period_end":%[3]t,"items":{"data":[{"price":{"id":"price_starter"}}]},%[4]s}`,
		p.id, status, cancelling, billingScope), at)
}

func (p *purchase) invoice(paid int64, scope string) int {
	return p.send("invoice.paid", fmt.Sprintf(`{"object":"invoice","id":"in_%[1]s","customer":"cus_%[1]s","currency":"brl","amount_paid":%[2]d,"amount_remaining":0,"billing_reason":"subscription_create","parent":{"subscription_details":{"subscription":"sub_%[1]s",%[3]s}},"lines":{"data":[{"period":{"start":%[4]d,"end":%[5]d},"pricing":{"price_details":{"price":"price_starter"}}}]}}`,
		p.id, paid, scope, p.now.Add(-time.Hour).Unix(), p.now.Add(29*24*time.Hour).Unix()))
}

// renewal is the paid invoice of a later month of the same subscription.
func (p *purchase) renewal(start, end time.Time) int {
	return p.send("invoice.paid", fmt.Sprintf(`{"object":"invoice","id":"in_%[1]s_next","customer":"cus_%[1]s","currency":"brl","amount_paid":9990,"amount_remaining":0,"billing_reason":"subscription_cycle","parent":{"subscription_details":{"subscription":"sub_%[1]s",%[2]s}},"lines":{"data":[{"period":{"start":%[3]d,"end":%[4]d},"pricing":{"price_details":{"price":"price_starter"}}}]}}`,
		p.id, billingScope, start.Unix(), end.Unix()))
}

func (p *purchase) payment() int {
	return p.send("invoice_payment.paid", fmt.Sprintf(`{"object":"invoice_payment","invoice":"in_%[1]s","payment":{"payment_intent":"pi_%[1]s"}}`, p.id))
}

func (p *purchase) refund(amount int64) int {
	return p.send("charge.refunded", fmt.Sprintf(`{"object":"charge","payment_intent":"pi_%s","currency":"brl","amount":9990,"amount_refunded":%d}`, p.id, amount))
}

func (p *purchase) dispute(typ, status string, at time.Time) int {
	return p.sendAt(typ, fmt.Sprintf(`{"object":"dispute","payment_intent":"pi_%s","currency":"brl","amount":9990,"status":%q}`, p.id, status), at)
}

func (p *purchase) expect(when string, active bool, state string) {
	p.t.Helper()
	st, err := p.billing.StatusByWorkspace(p.t.Context(), p.workspace)
	if err != nil || st.Active != active || st.State != state {
		p.t.Fatalf("%s: got %+v err=%v; want active=%v state=%s", when, st, err, active, state)
	}
}

func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, rest := range permutations(n - 1) {
		for at := range n {
			next := append([]int{}, rest[:at]...)
			next = append(next, n-1)
			out = append(out, append(next, rest[at:]...))
		}
	}
	return out
}

// BR-API-011: Stripe does not order webhook deliveries. A paying customer gets
// the plan, and a reversed payment loses it, in every order.
func TestBillingSettlesInEveryDeliveryOrder(t *testing.T) {
	pool := openTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	billing := testBilling(t, pool, cache, now)
	store := &Store{Pool: pool, AuthCache: cache, Billing: billing, Now: func() time.Time { return now }}
	next := 0
	buyer := func() *purchase {
		next++
		return newPurchase(t, store, billing, now, fmt.Sprintf("a%03d", next))
	}
	deliver := func(p *purchase, order []int, facts ...func() int) {
		t.Helper()
		for _, i := range order {
			if code := facts[i](); code != http.StatusOK {
				t.Fatalf("order %v fact %d: status %d", order, i, code)
			}
		}
	}

	t.Run("payment", func(t *testing.T) {
		for _, order := range permutations(4) {
			p := buyer()
			deliver(p, order, p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment)
			p.expect(fmt.Sprint(order), true, "active")
			if code := p.refund(9990); code != http.StatusOK {
				t.Fatalf("refund status %d", code)
			}
			p.expect(fmt.Sprint(order, " refunded"), false, "reversed")
		}
	})
	t.Run("refund before anything else", func(t *testing.T) {
		for _, order := range permutations(4) {
			p := buyer()
			if code := p.refund(9990); code != http.StatusOK {
				t.Fatalf("refund status %d", code)
			}
			deliver(p, order, p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment)
			p.expect(fmt.Sprint(order), false, "reversed")
		}
	})
	t.Run("dispute", func(t *testing.T) {
		pay := func() *purchase {
			p := buyer()
			deliver(p, []int{0, 1, 2, 3}, p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment)
			return p
		}
		p := pay()
		p.dispute("charge.dispute.created", "needs_response", now)
		p.expect("open dispute", false, "reversed")
		p.dispute("charge.dispute.closed", "won", now.Add(time.Second))
		p.expect("won dispute", true, "active")
		p.dispute("charge.dispute.created", "needs_response", now)
		p.expect("late opening after the close", true, "active")

		// Each opening suspends the term again until its own close.
		p.dispute("charge.dispute.created", "needs_response", now.Add(2*time.Second))
		p.expect("second dispute", false, "reversed")
		p.dispute("charge.dispute.closed", "won", now.Add(3*time.Second))
		p.expect("second dispute won", true, "active")

		p = pay()
		p.dispute("charge.dispute.created", "needs_response", now)
		p.dispute("charge.dispute.created", "needs_response", now.Add(2*time.Second))
		p.dispute("charge.dispute.closed", "won", now.Add(time.Second))
		p.expect("first close after the second opening", false, "reversed")

		p = pay()
		p.dispute("charge.dispute.closed", "won", now)
		p.dispute("charge.dispute.created", "needs_response", now)
		p.expect("opening and close in one second", true, "active")

		p = pay()
		p.dispute("charge.dispute.closed", "lost", now.Add(time.Second))
		p.dispute("charge.dispute.created", "needs_response", now)
		p.expect("lost dispute", false, "reversed")

		p = pay()
		p.refund(3000)
		p.expect("partial refund", true, "active")
		p.dispute("charge.dispute.created", "needs_response", now)
		p.dispute("charge.dispute.closed", "won", now.Add(time.Second))
		p.expect("won dispute keeps the partial refund", true, "active")
		var refunded int64
		if err := pool.QueryRow(t.Context(), `SELECT refunded FROM commercial_api_paid_terms t JOIN commercial_api_checkouts c ON c.id=t.checkout_id WHERE c.workspace_id=$1`, p.workspace).Scan(&refunded); err != nil || refunded != 3000 {
			t.Fatalf("refunded=%d err=%v", refunded, err)
		}
	})
	t.Run("an early renewal keeps the current term", func(t *testing.T) {
		defer func(clock func() time.Time) { billing.now = clock }(billing.now)
		p := buyer()
		deliver(p, []int{0, 1, 2, 3}, p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment)
		first := now.Add(29 * 24 * time.Hour)
		second := first.Add(30 * 24 * time.Hour)
		if code := p.renewal(first, second); code != http.StatusOK {
			t.Fatalf("renewal status %d", code)
		}
		for _, at := range []struct {
			when   string
			now    time.Time
			active bool
			state  string
			end    time.Time
		}{
			{"before the renewal starts", now, true, "active", first},
			{"last second of the first term", first.Add(-time.Second), true, "active", first},
			{"first second of the renewal", first, true, "active", second},
			{"after both terms", second, false, "processing", second},
			{"before the first term", now.Add(-2 * time.Hour), false, "processing", time.Time{}},
		} {
			billing.now = func() time.Time { return at.now }
			p.expect(at.when, at.active, at.state)
			if st, err := billing.StatusByWorkspace(t.Context(), p.workspace); err != nil || !st.End.Equal(at.end) {
				t.Fatalf("%s: end=%s err=%v; want %s", at.when, st.End, err, at.end)
			}
		}
	})
	t.Run("only the listed price in scope buys a term", func(t *testing.T) {
		for _, paid := range []int64{0, 1, 9989, 29990} {
			p := buyer()
			deliver(p, []int{0, 1}, p.session, p.contract)
			if code := p.invoice(paid, billingScope); code != http.StatusServiceUnavailable {
				t.Fatalf("paid %d: status %d", paid, code)
			}
			p.expect(fmt.Sprint("paid ", paid), false, "processing")
		}
		p := buyer()
		deliver(p, []int{0, 1}, p.session, p.contract)
		if code := p.invoice(9990, `"metadata":{"app":"abastevo","abastevo_billing_scope":"revendas"}`); code != http.StatusOK {
			t.Fatalf("another product's invoice: status %d", code)
		}
		p.expect("another product's invoice", false, "processing")
	})
	t.Run("a payment on an abandoned link stays visible to the operator", func(t *testing.T) {
		p := buyer()
		p.checkout(domain.PlanBusiness)
		deliver(p, []int{0, 1, 2, 3}, p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment)
		p.expect("abandoned link", false, "pending")
		health, err := OpsHealth(t.Context(), pool)
		if err != nil || health.LinkExceptions != 1 {
			t.Fatalf("health=%+v err=%v", health, err)
		}
	})
	t.Run("simultaneous deliveries", func(t *testing.T) {
		p := buyer()
		payloads := [][]byte{}
		for i, object := range []struct{ typ, body string }{
			{"checkout.session.completed", p.sessionObject(nil)},
			{"customer.subscription.created", fmt.Sprintf(`{"object":"subscription","id":"sub_%[1]s","customer":"cus_%[1]s","status":"active","items":{"data":[{"price":{"id":"price_starter"}}]},%[2]s}`, p.id, billingScope)},
			{"invoice.paid", fmt.Sprintf(`{"object":"invoice","id":"in_%[1]s","customer":"cus_%[1]s","currency":"brl","amount_paid":9990,"amount_remaining":0,"billing_reason":"subscription_create","parent":{"subscription_details":{"subscription":"sub_%[1]s",%[2]s}},"lines":{"data":[{"period":{"start":%[3]d,"end":%[4]d},"pricing":{"price_details":{"price":"price_starter"}}}]}}`, p.id, billingScope, now.Add(-time.Hour).Unix(), now.Add(29*24*time.Hour).Unix())},
			{"invoice_payment.paid", fmt.Sprintf(`{"object":"invoice_payment","invoice":"in_%[1]s","payment":{"payment_intent":"pi_%[1]s"}}`, p.id)},
		} {
			payload := fmt.Appendf(nil, `{"id":"evt_par%d","object":"event","api_version":%q,"type":%q,"livemode":false,"created":%d,"data":{"object":%s}}`, i, stripe.APIVersion, object.typ, now.Unix(), object.body)
			payloads = append(payloads, payload, payload)
		}
		var wg sync.WaitGroup
		codes := make([]int, len(payloads))
		for i, payload := range payloads {
			wg.Go(func() { codes[i] = p.deliver(payload) })
		}
		wg.Wait()
		for i, code := range codes {
			if code != http.StatusOK {
				t.Fatalf("delivery %d: status %d", i, code)
			}
		}
		p.expect("simultaneous", true, "active")
	})
}

// bound reports whether the reserved checkout carries a subscription, and how
// many operator cases name its session.
func (p *purchase) bound() (bool, int) {
	p.t.Helper()
	var bound bool
	var cases int
	if err := p.billing.pool.QueryRow(p.t.Context(), `
		SELECT (SELECT subscription_digest IS NOT NULL FROM commercial_api_checkouts WHERE id = $1),
		       (SELECT count(*) FROM commercial_api_link_exceptions WHERE session_digest = $2 AND reason = 'UNBOUND_REFERENCE')
	`, strings.TrimPrefix(p.reference, checkoutPrefix), hashID("session", "cs_"+p.id)).Scan(&bound, &cases); err != nil {
		p.t.Fatal(err)
	}
	return bound, cases
}

// waitForLocks returns when n statements of this database wait for a row, or
// when done says that nothing is left to wait for.
func waitForLocks(t *testing.T, pool *pgxpool.Pool, n int, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for %d blocked statements: %v", n, err)
		}
		if waiting >= n || done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// UC-API-08: a deleted owner keeps no renewal. A payment that completes on a
// link opened before the deletion goes to the operator, and a deletion that
// meets a binding waits for it and is then refused.
func TestBillingNeverBindsADeletedAccount(t *testing.T) {
	pool := openTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	billing := testBilling(t, pool, cache, now)
	store := &Store{Pool: pool, AuthCache: cache, Billing: billing, Now: func() time.Time { return now }}
	const setStatus = `UPDATE accounts SET status = $2 WHERE id = $1`
	expect := func(t *testing.T, p *purchase, bound bool, cases int) {
		t.Helper()
		if gotBound, gotCases := p.bound(); gotBound != bound || gotCases != cases {
			t.Fatalf("bound=%v cases=%d; want bound=%v cases=%d", gotBound, gotCases, bound, cases)
		}
	}

	t.Run("deleted before the payment", func(t *testing.T) {
		p := newPurchase(t, store, billing, now, "del1")
		if _, err := pool.Exec(t.Context(), setStatus, p.account, "deleted"); err != nil {
			t.Fatal(err)
		}
		if code := p.session(); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		expect(t, p, false, 1)
	})
	t.Run("suspended owner still owns the renewal", func(t *testing.T) {
		p := newPurchase(t, store, billing, now, "del2")
		if _, err := pool.Exec(t.Context(), setStatus, p.account, "suspended"); err != nil {
			t.Fatal(err)
		}
		if code := p.session(); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		expect(t, p, true, 0)
		if _, err := pool.Exec(t.Context(), setStatus, p.account, "deleted"); err == nil {
			t.Fatal("an open renewal did not stop the deletion")
		}
	})
	t.Run("deletion during the binding", func(t *testing.T) {
		p := newPurchase(t, store, billing, now, "del3")
		// Hold the reservation, so that the delivery stops in the middle.
		hold, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(context.Background()) }()
		if _, err := hold.Exec(t.Context(), `SELECT 1 FROM commercial_api_checkouts WHERE id = $1 FOR UPDATE`, strings.TrimPrefix(p.reference, checkoutPrefix)); err != nil {
			t.Fatal(err)
		}
		delivered := make(chan int, 1)
		go func() { delivered <- p.session() }()
		waitForLocks(t, pool, 1, func() bool { return len(delivered) > 0 })
		deleted := make(chan error, 1)
		go func() {
			_, err := pool.Exec(t.Context(), setStatus, p.account, "deleted")
			deleted <- err
		}()
		waitForLocks(t, pool, 2, func() bool { return len(deleted) > 0 })
		if err := hold.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if code := <-delivered; code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		var refused *pgconn.PgError
		if err := <-deleted; !errors.As(err, &refused) || refused.ConstraintName != "commercial_api_renewal_open" {
			t.Fatalf("deletion beside a binding: %v", err)
		}
		expect(t, p, true, 0)
	})
	t.Run("payment during the deletion", func(t *testing.T) {
		p := newPurchase(t, store, billing, now, "del4")
		deletion, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = deletion.Rollback(context.Background()) }()
		if _, err := deletion.Exec(t.Context(), setStatus, p.account, "deleted"); err != nil {
			t.Fatal(err)
		}
		delivered := make(chan int, 1)
		go func() { delivered <- p.session() }()
		waitForLocks(t, pool, 1, func() bool { return len(delivered) > 0 })
		if err := deletion.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if code := <-delivered; code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		expect(t, p, false, 1)
	})
}

// BR-API-011: a reservation binds only the complete, paid checkout of the exact
// link and plan it was made for. Anything else in scope waits for the operator.
func TestBillingBindsOnlyTheReservedPaidCheckout(t *testing.T) {
	pool := openTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	billing := testBilling(t, pool, cache, now)
	store := &Store{Pool: pool, AuthCache: cache, Billing: billing, Now: func() time.Time { return now }}
	p := newPurchase(t, store, billing, now, "terms")
	for name, with := range map[string]map[string]any{
		"unpaid":           {"payment_status": "unpaid"},
		"nothing to pay":   {"payment_status": "no_payment_required"},
		"open session":     {"status": "open"},
		"single payment":   {"mode": "payment"},
		"another currency": {"currency": "usd"},
		"another amount":   {"amount_total": 29990},
		"another link":     {"payment_link": "plink_business"},
		"no link":          {"payment_link": nil},
	} {
		if code := p.send("checkout.session.completed", p.sessionObject(with)); code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d", name, code)
		}
		if bound, cases := p.bound(); bound || cases != 0 {
			t.Fatalf("%s: bound=%v cases=%d", name, bound, cases)
		}
	}
	if code := p.session(); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if bound, _ := p.bound(); !bound {
		t.Fatal("the reserved paid checkout did not bind")
	}
}

// Stripe never reopens a cancelled subscription, and facts of one second have
// one result whatever order they arrive in.
func TestBillingContractStateFollowsStripe(t *testing.T) {
	pool := openTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	billing := testBilling(t, pool, cache, now)
	store := &Store{Pool: pool, AuthCache: cache, Billing: billing, Now: func() time.Time { return now }}
	type fact struct {
		status     string
		cancelling bool
		at         time.Duration
	}
	for i, tc := range []struct {
		name       string
		facts      []fact
		state      string
		cancelling bool
	}{
		{"a later active never reopens a cancelled one", []fact{{"canceled", false, 0}, {"active", false, time.Second}}, "cancelled", false},
		{"an expired start is over", []fact{{"incomplete", false, 0}, {"incomplete_expired", false, time.Second}}, "cancelled", false},
		{"a paused one is not up to date", []fact{{"active", false, 0}, {"paused", false, time.Second}}, "past_due", false},
		{"cancelling after active in one second", []fact{{"active", false, 0}, {"active", true, 0}}, "active", true},
		{"cancelling before active in one second", []fact{{"active", true, 0}, {"active", false, 0}}, "active", true},
		{"a renewal kept later", []fact{{"active", true, 0}, {"active", false, time.Second}}, "active", false},
		{"payment recovered later", []fact{{"past_due", false, 0}, {"active", false, time.Second}}, "active", false},
		{"an old fact arrives last", []fact{{"past_due", false, time.Second}, {"active", false, 0}}, "past_due", false},
	} {
		p := newPurchase(t, store, billing, now, fmt.Sprintf("state%d", i))
		for _, f := range tc.facts {
			if code := p.subscription("customer.subscription.updated", f.status, f.cancelling, now.Add(f.at)); code != http.StatusOK {
				t.Fatalf("%s: status %d", tc.name, code)
			}
		}
		var state string
		var cancelling bool
		if err := pool.QueryRow(t.Context(), `SELECT state, cancelling FROM commercial_api_contracts WHERE subscription_digest = $1`, hashID("sub", "sub_"+p.id)).Scan(&state, &cancelling); err != nil {
			t.Fatal(err)
		}
		if state != tc.state || cancelling != tc.cancelling {
			t.Errorf("%s: state=%s cancelling=%v; want %s %v", tc.name, state, cancelling, tc.state, tc.cancelling)
		}
	}
	// A subscription keeps the customer it was sold to.
	p := newPurchase(t, store, billing, now, "customer")
	p.contract()
	other := fmt.Sprintf(`{"object":"subscription","id":"sub_%s","customer":"cus_other","status":"canceled","items":{"data":[{"price":{"id":"price_starter"}}]},%s}`, p.id, billingScope)
	if code := p.sendAt("customer.subscription.deleted", other, now.Add(time.Second)); code != http.StatusOK {
		t.Fatalf("another customer: status %d", code)
	}
	var state string
	if err := pool.QueryRow(t.Context(), `SELECT state FROM commercial_api_contracts WHERE subscription_digest = $1`, hashID("sub", "sub_"+p.id)).Scan(&state); err != nil || state != "active" {
		t.Fatalf("another customer: state=%s err=%v", state, err)
	}
}

// BR-API-011: the endpoint answers only for this merchant account, this mode
// and a plausible event time.
func TestBillingRefusesEventsOfAnotherAccountOrMode(t *testing.T) {
	pool := openTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	billing := testBilling(t, pool, cache, now)
	store := &Store{Pool: pool, AuthCache: cache, Billing: billing, Now: func() time.Time { return now }}
	p := newPurchase(t, store, billing, now, "envelope")
	event := func(with map[string]any) int {
		t.Helper()
		body := map[string]any{"id": "evt_envelope", "object": "event", "api_version": stripe.APIVersion, "type": "checkout.session.completed",
			"livemode": false, "created": now.Unix(), "data": map[string]any{"object": json.RawMessage(p.sessionObject(nil))}}
		maps.Copy(body, with)
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return p.deliver(raw)
	}
	for name, with := range map[string]map[string]any{
		"another account": {"account": "acct_other"},
		"live mode":       {"livemode": true},
		"no time":         {"created": 0},
		"future time":     {"created": now.Add(stripeTol + time.Second).Unix()},
	} {
		if code := event(with); code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, code)
		}
	}
	if bound, cases := p.bound(); bound || cases != 0 {
		t.Fatalf("bound=%v cases=%d", bound, cases)
	}
	if code := event(map[string]any{"created": now.Add(stripeTol).Unix()}); code != http.StatusOK {
		t.Fatalf("an event inside the tolerance: status %d", code)
	}
	if bound, _ := p.bound(); !bound {
		t.Fatal("the refused events used up the event id")
	}
}

// Issuing a key holds the workspace row; reading its paid plan must not need a
// second connection while the pool is full of issuers.
func TestParallelKeyIssueNeverExhaustsThePool(t *testing.T) {
	wide := openTestDB(t)
	cfg := wide.Config().Copy()
	cfg.MaxConns, cfg.MinConns = 2, 0
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	now := time.Now().UTC().Truncate(time.Second)
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	verifier, err := domain.NewKeyVerifier([]byte("0123456789abcdef0123456789abcdef"), nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{Pool: pool, Verifier: verifier, AuthCache: cache, Billing: testBilling(t, pool, cache, now), Now: func() time.Time { return now }}
	ws, err := store.CreateWorkspace(t.Context(), seedAccount(t, pool), "Paralelo", "", "erp", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			_, _, _ = store.IssueKey(ctx, ws.ID, fmt.Sprintf("Chave %d", i), []string{domain.ScopeStations}, nil, now.Add(48*time.Hour))
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		t.Fatal("key issue stalled on its own pool")
	}
}
