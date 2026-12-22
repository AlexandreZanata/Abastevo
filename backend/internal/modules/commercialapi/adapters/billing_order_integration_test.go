//go:build integration

package adapters

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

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

func (p *purchase) session() int {
	return p.send("checkout.session.completed", fmt.Sprintf(`{"object":"checkout.session","id":"cs_%[1]s","customer":"cus_%[1]s","subscription":"sub_%[1]s","invoice":"in_%[1]s","client_reference_id":%[2]q,%[3]s}`, p.id, p.reference, billingScope))
}

func (p *purchase) contract() int {
	return p.send("customer.subscription.created", fmt.Sprintf(`{"object":"subscription","id":"sub_%[1]s","customer":"cus_%[1]s","status":"active","items":{"data":[{"price":{"id":"price_starter"}}]},%[2]s}`, p.id, billingScope))
}

func (p *purchase) invoice(paid int64, scope string) int {
	return p.send("invoice.paid", fmt.Sprintf(`{"object":"invoice","id":"in_%[1]s","customer":"cus_%[1]s","currency":"brl","amount_paid":%[2]d,"amount_remaining":0,"billing_reason":"subscription_create","parent":{"subscription_details":{"subscription":"sub_%[1]s",%[3]s}},"lines":{"data":[{"period":{"start":%[4]d,"end":%[5]d},"pricing":{"price_details":{"price":"price_starter"}}}]}}`,
		p.id, paid, scope, p.now.Add(-time.Hour).Unix(), p.now.Add(29*24*time.Hour).Unix()))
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
			{"checkout.session.completed", fmt.Sprintf(`{"object":"checkout.session","id":"cs_%[1]s","customer":"cus_%[1]s","subscription":"sub_%[1]s","invoice":"in_%[1]s","client_reference_id":%[2]q,%[3]s}`, p.id, p.reference, billingScope)},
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
