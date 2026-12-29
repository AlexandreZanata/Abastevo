//go:build integration

package adapters_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

// The normal HTTP gateway and script-provisioned runtime role run against
// real PostGIS. Only the provider is synthetic (Stripe's signed test payloads).
func TestFiscalStripeCompanyActivation(t *testing.T) {
	for _, cause := range []string{"refund", "duplicate_session", "late_checkout"} {
		t.Run(cause, func(t *testing.T) { runFiscalBilling(t, cause) })
	}
}

func runFiscalBilling(t *testing.T, cause string) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := config.FiscalConfig{Mode: "test", Sales: true, Secret: "whsec_" + strings.Repeat("t", 32), Portal: "https://billing.stripe.com/p/login/test_portal", Offers: map[string]config.CommercialStripeOffer{}}
	for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
		cfg.Offers[plan] = config.CommercialStripeOffer{PriceID: "price_" + plan, PaymentLinkID: "plink_" + plan, PaymentLinkURL: "https://buy.stripe.com/test_" + plan}
	}
	service, hook, err := billing.Register(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	x.router = chi.NewRouter()
	x.router.Method(http.MethodPost, "/v1/fiscal/webhook", hook)
	if err = enterprisesuite.Register(x.router, enterprisesuite.Options{Enabled: true, FiscalBilling: service, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: pool, Accounts: x.accounts}); err != nil {
		t.Fatal(err)
	}
	const checkout = "/fiscal/checkout/start"
	const post = "/fiscal/entries/post"
	view := func(want string) {
		t.Helper()
		m := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", ""))
		b := m["billing"].(map[string]any)
		if b["state"] != want || b["can_write"] != (want == "ACTIVE") {
			t.Fatalf("want %s access, got %v", want, b)
		}
	}
	checkBilling := func(state string) {
		t.Helper()
		for _, tc := range []struct {
			actor matrixPerson
			owner bool
		}{{x.owner, true}, {x.finance, false}} {
			got := x.valid(t, "EnterpriseFiscalOverview", x.call(t, tc.actor, "/fiscal/overview/read", map[string]any{}, 200, "", ""))["billing"].(map[string]any)
			portal := ""
			if tc.owner && state == "ACTIVE" {
				portal = cfg.Portal
			}
			if got["sales"] != (tc.owner && state == "UNPAID") || got["portal_url"] != portal || got["can_write"] != (state == "ACTIVE") || got["state"] != state {
				t.Fatalf("unexpected billing controls for owner=%t, state=%q", tc.owner, state)
			}
		}
	}
	cmd := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
	view("UNPAID")
	if cause == "refund" {
		checkBilling("UNPAID")
	}
	x.call(t, x.owner, "/fiscal/clients/list", map[string]any{}, 200, "", "")
	x.call(t, x.finance, checkout, cmd, 403, "FORBIDDEN", "subs.plan.manage")
	activate := func() string {
		return x.valid(t, "EnterpriseFiscalLink", x.call(t, x.owner, checkout, cmd, 200, "", ""))["url"].(string)
	}
	link := activate()
	if link != activate() {
		t.Fatal("retry failed to recover checkout")
	}
	u, err := url.Parse(link)
	if err != nil || u.Host != "buy.stripe.com" || u.Path != "/test_STARTER" {
		t.Fatal("wrong hosted test link")
	}
	ref := u.Query().Get("client_reference_id")
	if !strings.HasPrefix(ref, "fiscal_") || len(ref) != 71 || strings.Contains(ref, x.owner.member) {
		t.Fatal("unguarded reference")
	}
	original := map[string]any{"operation_id": cmd["operation_id"], "schema_version": 1, "plan": "STARTER"}
	cmd["plan"] = "BUSINESS"
	x.call(t, x.owner, checkout, cmd, 409, "OPERATION_ID_REUSED", "")
	cmd["operation_id"] = onboardingID(t)
	x.call(t, x.owner, checkout, cmd, 409, "CONFLICT", "")
	now := time.Now().Unix()
	beforeCheckout := "UNPAID"
	if cause == "late_checkout" {
		// Only the disposable database owner can age this fixture.
		tag, err := x.f.Admin.Exec(t.Context(), "UPDATE fiscal_checkouts SET created_at=clock_timestamp()-interval '31 minutes' WHERE org_id=$1 AND operation_id=$2", x.scope.OrgID().String(), original["operation_id"])
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("age reservation", err)
		}
		beforeCheckout = "REVIEW"
		view(beforeCheckout)
		x.call(t, x.owner, checkout, cmd, 409, "CONFLICT", "")
		x.call(t, x.owner, checkout, original, 409, "CONFLICT", "")
		// This event was created after 29 minutes, received after 31.
		now -= 120
	}
	if cause == "renewal" {
		// A late delivery into the final seconds of a 30-day fixture term.
		// Keep the production database clock, reducer and signatures in use.
		now -= 30*86400 - 15
		beforeCheckout = "REVIEW" // The reservation window elapsed before signed checkout delivery.
		tag, e := x.f.Admin.Exec(t.Context(), "UPDATE fiscal_checkouts SET created_at=to_timestamp($1::bigint) WHERE org_id=$2 AND operation_id=$3", now, x.scope.OrgID().String(), original["operation_id"])
		if e != nil || tag.RowsAffected() != 1 {
			t.Fatal("age first billing term", e)
		}
	}
	end := now + 30*86400
	meta := `{"app":"abastevo","abastevo_billing_scope":"fiscal"}`
	deliverAttempt := func(id, kind, object string, pending, want int) {
		t.Helper()
		body := []byte(fmt.Sprintf(`{"id":"evt_%s","type":%q,"object":"event","api_version":%q,"created":%d,"livemode":false,"pending_webhooks":%d,"data":{"object":%s}}`, id, kind, stripe.APIVersion, now, pending, object))
		req := httptest.NewRequest("POST", "/v1/fiscal/webhook", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: cfg.Secret, Timestamp: time.Now()}).Header)
		w := httptest.NewRecorder()
		x.router.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("signed %s got %d want %d", kind, w.Code, want)
		}
	}
	deliver := func(id, kind, object string, want int) {
		t.Helper()
		deliverAttempt(id, kind, object, 1, want)
	}
	payment := `{"object":"invoice_payment","id":"inpay_one","livemode":false,"invoice":"in_one","payment":{"type":"payment_intent","payment_intent":"pi_one"},"currency":"brl","amount_paid":29990,"amount_requested":29990,"is_default":true,"status":"paid"}`
	var deliveries sync.WaitGroup
	for n := range 8 {
		deliveries.Go(func() { deliverAttempt("pay", "invoice_payment.paid", payment, n, 200) })
	}
	deliveries.Wait()
	deliver("pay", "invoice_payment.paid", strings.ReplaceAll(payment, "pi_one", "pi_two"), 409)
	deliver("pay", "invoice_payment.paid", strings.ReplaceAll(payment, "29990", "59990"), 409)
	subscription := func() string {
		return fmt.Sprintf(`{"object":"subscription","id":"sub_one","customer":"cus_one","livemode":false,"currency":"brl","collection_method":"charge_automatically","status":"active","latest_invoice":"in_one","metadata":%s,"items":{"has_more":false,"data":[{"subscription":"sub_one","current_period_start":%d,"current_period_end":%d,"quantity":1,"price":{"id":"price_STARTER","unit_amount":29990,"currency":"brl","recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}}]}}`, meta, now, end)
	}
	deliver("sub", "customer.subscription.created", subscription(), 200)
	view(beforeCheckout)
	checkoutBody := fmt.Sprintf(`{"object":"checkout.session","id":"cs_test_one","livemode":false,"status":"complete","mode":"subscription","payment_status":"paid","payment_method_types":["card"],"payment_link":"plink_STARTER","amount_total":29990,"currency":"brl","client_reference_id":%q,"subscription":"sub_one","invoice":"in_one","customer":"cus_one","metadata":%s}`, ref, meta)
	deliver("checkout", "checkout.session.completed", checkoutBody, 200)
	view("REVIEW")
	invoice := func() string {
		return fmt.Sprintf(`{"object":"invoice","id":"in_one","customer":"cus_one","livemode":false,"currency":"brl","amount_due":29990,"amount_paid":29990,"amount_remaining":0,"amount_paid_off_stripe":0,"status":"paid","status_transitions":{"paid_at":%d},"collection_method":"charge_automatically","billing_reason":"subscription_create","parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_one","metadata":%s}},"lines":{"has_more":false,"data":[{"currency":"brl","quantity":1,"amount":29990,"pricing":{"type":"price_details","price_details":{"price":"price_STARTER"}},"parent":{"type":"subscription_item_details","subscription_item_details":{"subscription":"sub_one","proration":false}},"period":{"start":%d,"end":%d}}]}}`, now, meta, now, end)
	}
	deliver("invoice", "invoice.paid", invoice(), 200)
	view("ACTIVE")
	if cause == "refund" {
		checkBilling("ACTIVE")
	}
	if cause == "renewal" {
		advance := func() {
			// Wait for the actual half-open boundary on PostgreSQL, not an estimated delay.
			if _, e := x.f.Admin.Exec(t.Context(), "SELECT pg_sleep(GREATEST(0,$1::bigint-extract(epoch FROM clock_timestamp())))", end); e != nil {
				t.Fatal(e)
			}
			view("REVIEW")
			now, end = end, end+30*86400
			next := strings.NewReplacer("in_one", "in_two", "inpay_one", "inpay_two", "pi_one", "pi_two", "subscription_create", "subscription_cycle")
			deliver("sub2", "customer.subscription.updated", next.Replace(subscription()), 200)
			deliver("invoice2", "invoice.paid", next.Replace(invoice()), 200)
			view("REVIEW")
			deliver("pay2", "invoice_payment.paid", next.Replace(payment), 200)
			view("ACTIVE")
		}
		x.testRenewal(t, advance)
		return
	}
	if cause == "read_quota" {
		x.testReadQuota(t)
		return
	}
	sale := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "kind": "SERVICE", "amount_centavos": 2300}
	x.call(t, x.owner, post, sale, 200, "", "")
	d := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "sale_id": sale["operation_id"], "model": "55"}
	x.call(t, x.owner, "/fiscal/drafts/create", d, 422, "VALIDATION_FAILED", "")
	d["model"] = "NFSE"
	x.call(t, x.owner, "/fiscal/drafts/create", d, 200, "", "")
	settle := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "kind": "SETTLE", "amount_centavos": 300, "entry_id": sale["operation_id"], "revision": 1, "reference": "SYNTHETIC-BILLING", "method": "CASH"}
	x.call(t, x.finance, fiscalCashRecord, settle, 200, "", "")
	var afterRefund func()
	if cause == "machine" {
		afterRefund = x.testMachine(t)
	}
	if cause == "duplicate_session" {
		other := strings.NewReplacer(ref, "fiscal_"+strings.Repeat("b", 64), "sub_one", "sub_other", "in_one", "in_other", "cus_one", "cus_other").Replace(checkoutBody)
		deliver("other", "checkout.session.completed", other, 200)
	} else {
		deliver("refund", "charge.refunded", `{"object":"charge","id":"ch_one","livemode":false,"payment_intent":"pi_one","currency":"brl","amount":29990,"amount_refunded":500}`, 200)
	}
	view("REVIEW")
	if afterRefund != nil {
		afterRefund()
	}
	if x.call(t, x.finance, fiscalCashRecord, settle, 200, "", "")["replayed"] != true {
		t.Fatal("lost pre-suspension cash receipt")
	}
	settle["operation_id"], settle["revision"], settle["reference"] = onboardingID(t), 2, "SYNTHETIC-BILLING2"
	x.call(t, x.finance, fiscalCashRecord, settle, 403, "ENTITLEMENT_REQUIRED", "")
	history := x.call(t, x.finance, fiscalCashHistory, map[string]any{"entry_id": sale["operation_id"]}, 200, "", "")
	if len(history["events"].([]any)) != 1 || history["item"].(map[string]any)["paid_centavos"] != float64(300) {
		t.Fatal("review status altered cash position")
	}
	sale["operation_id"] = onboardingID(t)
	x.call(t, x.owner, post, sale, 403, "ENTITLEMENT_REQUIRED", "")
}
