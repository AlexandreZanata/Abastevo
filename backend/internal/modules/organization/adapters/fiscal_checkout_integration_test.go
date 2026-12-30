//go:build integration

package adapters_test

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestFiscalMachineIntermediateRenewal(t *testing.T) {
	runFiscalBilling(t, "intermediate")
}

func TestFiscalStripeLinkBinding(t *testing.T) {
	for _, cause := range []string{"extra_link", "wrong_reference", "missing_reference"} {
		t.Run(cause, func(t *testing.T) { runFiscalBilling(t, cause) })
	}
}

const fiscalStripeMetadata = `{"app":"abastevo","abastevo_billing_scope":"fiscal"}`

func fiscalCompletedSession(linkID, ref string) string {
	reference := ""
	if ref != "" {
		reference = fmt.Sprintf(`"client_reference_id":%q,`, ref)
	}
	slot := "starter_01"
	if linkID == "plink_STARTER_EXTRA" {
		slot = "starter_02"
	}
	meta := strings.TrimSuffix(fiscalStripeMetadata, "}") + fmt.Sprintf(`,"abastevo_fiscal_link_policy":"single_use_v1","abastevo_fiscal_slot":%q}`, slot)
	return fmt.Sprintf(`{"object":"checkout.session","id":"cs_test_one","livemode":false,"status":"complete","mode":"subscription","payment_status":"paid","payment_method_types":["card"],"payment_link":%q,"amount_total":29990,"currency":"brl",%s"subscription":"sub_one","invoice":"in_one","customer":"cus_one","metadata":%s}`, linkID, reference, meta)
}

func fiscalSignedDelivery(x splitFixture, secret string, created int64, id, kind, object string, pending int) int {
	body := []byte(fmt.Sprintf(`{"id":"evt_%s","type":%q,"object":"event","api_version":%q,"created":%d,"livemode":false,"pending_webhooks":%d,"data":{"object":%s}}`, id, kind, stripe.APIVersion, created, pending, object))
	req := httptest.NewRequest("POST", "/v1/fiscal/webhook", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret, Timestamp: time.Now()}).Header)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, req)
	return w.Code
}

func runFiscalBilling(t *testing.T, cause string) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	misdirected := cause == "wrong_reference" || cause == "missing_reference"
	extra := misdirected || cause == "extra_link"
	cfg := fiscalCheckoutConfig(extra || cause == "burst")
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	linkPath, linkID := "/test_STARTER", "plink_STARTER"
	var otherRef string
	var checkUnaffected func()
	if extra {
		other := secondCheckoutCompany(t, x)
		first := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
		reserved := pendingCheckout(t, other, first, linkPath)
		_, otherRef, _ = strings.Cut(reserved, "?client_reference_id=")
		checkUnaffected = func() {
			t.Helper()
			status := other.call(t, other.owner, "/fiscal/overview/read", map[string]any{}, 200, "", "")["billing"].(map[string]any)
			if status["state"] != "UNPAID" || status["can_write"] != false || status["sales"] != false ||
				pendingCheckout(t, other, first, "/test_STARTER") != reserved {
				t.Fatal("a different organization's payment affected this pending checkout")
			}
			checkCheckoutRecords(t, other, first, 1)
		}
		linkPath, linkID = "/test_STARTER_EXTRA", "plink_STARTER_EXTRA"
	}
	const checkout = "/fiscal/checkout/start"
	const post = "/fiscal/entries/post"
	view := func(want string) {
		t.Helper()
		m := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", ""))
		b := m["billing"].(map[string]any)
		if b["state"] != want || b["can_write"] != (want == "ACTIVE" || want == "GRACE") {
			t.Fatalf("expected %s billing access", want)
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
	if err != nil || u.Host != "buy.stripe.com" || u.Path != linkPath {
		t.Fatal("wrong hosted test link")
	}
	ref := u.Query().Get("client_reference_id")
	if !strings.HasPrefix(ref, "fiscal_") || len(ref) != 71 || strings.Contains(ref, x.owner.member) || ref == otherRef {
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
	if cause == "renewal" || cause == "intermediate" {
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
	meta := fiscalStripeMetadata
	deliverAttempt := func(id, kind, object string, pending, want int) {
		t.Helper()
		if got := fiscalSignedDelivery(x, cfg.Secret, now, id, kind, object, pending); got != want {
			t.Errorf("signed %s got %d want %d", kind, got, want)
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
	reference := ref
	if cause == "wrong_reference" {
		reference = otherRef
	} else if cause == "missing_reference" {
		reference = ""
	}
	checkoutBody := fiscalCompletedSession(linkID, reference)
	deliver("checkout", "checkout.session.completed", checkoutBody, 200)
	view("REVIEW")
	invoice := func() string {
		return fmt.Sprintf(`{"object":"invoice","id":"in_one","customer":"cus_one","livemode":false,"currency":"brl","amount_due":29990,"amount_paid":29990,"amount_remaining":0,"amount_paid_off_stripe":0,"status":"paid","status_transitions":{"paid_at":%d},"collection_method":"charge_automatically","billing_reason":"subscription_create","parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_one","metadata":%s}},"lines":{"has_more":false,"data":[{"currency":"brl","quantity":1,"amount":29990,"pricing":{"type":"price_details","price_details":{"price":"price_STARTER"}},"parent":{"type":"subscription_item_details","subscription_item_details":{"subscription":"sub_one","proration":false}},"period":{"start":%d,"end":%d}}]}}`, now, meta, now, end)
	}
	deliver("invoice", "invoice.paid", invoice(), 200)
	if extra {
		checkUnaffected()
		var linked int
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal_stripe_events e
			JOIN fiscal_checkouts c ON c.link_digest=e.link_digest
			WHERE e.event_type='checkout.session.completed' AND c.org_id=$1 AND e.link_digest<>''
			AND to_jsonb(e)::text !~ 'plink_|buy[.]stripe[.]com'`, x.scope.OrgID().String()).Scan(&linked); err != nil || linked != 1 {
			t.Fatal("signed checkout evidence missing its unique private link binding")
		}
	}
	if misdirected {
		// The other signed events form a complete paid subscription. A missing
		// or substituted browser reference must still prevent this grant.
		view("REVIEW")
		x.call(t, x.owner, checkout, original, 409, "CONFLICT", "")
		x.call(t, x.owner, post, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 100}, 403, "ENTITLEMENT_REQUIRED", "")
		checkCheckoutRecords(t, x, original, 1)
		return
	}
	view("ACTIVE")
	if cause == "sustained" {
		x.testSustained(t)
		return
	}
	if cause == "burst" {
		// B-BR-FIS-028. Two paid organizations share only the catalog and
		// serving pool. Neither has a journal entry or metered call yet.
		other := secondCheckoutCompany(t, x)
		other.finance = other.as(t, "FINANCE", "ORG")
		order := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
		reserved := pendingCheckout(t, other, order, "/test_STARTER_EXTRA")
		_, secondRef, ok := strings.Cut(reserved, "?client_reference_id=")
		if !ok || secondRef == ref {
			t.Fatal("second checkout lacks an independent reference")
		}
		// Generate both the event time and the paid term after reservation.
		now = time.Now().Unix()
		end = now + 30*86400
		second := strings.NewReplacer(
			"cs_test_one", "cs_test_burst", "cus_one", "cus_burst", "sub_one", "sub_burst",
			"in_one", "in_burst", "inpay_one", "inpay_burst", "pi_one", "pi_burst",
		)
		deliver("burst_checkout", "checkout.session.completed", second.Replace(fiscalCompletedSession(cfg.ExtraLinks["STARTER"][0].PaymentLinkID, secondRef)), 200)
		deliver("burst_sub", "customer.subscription.created", second.Replace(subscription()), 200)
		deliver("burst_invoice", "invoice.paid", second.Replace(invoice()), 200)
		deliver("burst_pay", "invoice_payment.paid", second.Replace(payment), 200)
		status := other.call(t, other.owner, "/fiscal/overview/read", map[string]any{}, 200, "", "")["billing"].(map[string]any)
		if status["state"] != "ACTIVE" || status["can_write"] != true {
			t.Fatal("second checkout did not activate independently")
		}
		view("ACTIVE")
		runFiscalBurst(t, x, other, pool)
		return
	}
	if cause == "refund" {
		checkBilling("ACTIVE")
	}
	if cause == "intermediate" {
		// Let the client exist during the initial paid term. Compress the
		// middle term into one second without changing the database clock.
		c := x.integration(t, "ledger.write")
		if _, err := x.f.Admin.Exec(t.Context(), "SELECT pg_sleep(GREATEST(0,$1::bigint-extract(epoch FROM clock_timestamp())))", end+1); err != nil {
			t.Fatal(err)
		}
		now, end = end, end+1
		second := strings.NewReplacer("in_one", "in_two", "inpay_one", "inpay_two", "pi_one", "pi_two", "subscription_create", "subscription_cycle")
		middle, sub2, invoice2 := now, second.Replace(subscription()), second.Replace(invoice())
		now, end = end, end+28*86400
		third := strings.NewReplacer("in_one", "in_three", "inpay_one", "inpay_three", "pi_one", "pi_three", "subscription_create", "subscription_cycle")
		deliver("sub3", "customer.subscription.updated", third.Replace(subscription()), 200)
		deliver("invoice3", "invoice.paid", third.Replace(invoice()), 200)
		deliver("pay3", "invoice_payment.paid", third.Replace(payment), 200)
		sale := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 400}
		blocked := func() {
			t.Helper()
			view("REVIEW")
			x.clients(t, 0, false)
			x.call(t, x.owner, post, sale, 403, "ENTITLEMENT_REQUIRED", "")
			c.check(t, c.sign(t, "entries/post", sale, 0), 403, "FORBIDDEN", 0)
			var effects int
			err := x.f.Admin.QueryRow(t.Context(), `SELECT
                (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1) +
                (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1) +
                (SELECT count(*) FROM org_fiscal_usage WHERE org_id=$1)`, c.org).Scan(&effects)
			if err != nil || effects != 0 {
				t.Fatal("a blocked renewal affected the journal, requests or quota", err)
			}
		}
		blocked()
		now = middle
		deliver("sub2", "customer.subscription.updated", sub2, 200)
		deliver("pay2", "invoice_payment.paid", second.Replace(payment), 200)
		blocked()
		// A late paid invoice restores only the current term. A later
		// partial refund on the middle term must put it back under review.
		deliver("invoice2", "invoice.paid", invoice2, 200)
		view("ACTIVE")
		x.clients(t, 0, true)
		c.check(t, c.sign(t, "entries/post", sale, 0), 200, "", 1)
		deliver("refund2", "charge.refunded", `{"object":"charge","id":"ch_two","livemode":false,"payment_intent":"pi_two","currency":"brl","amount":29990,"amount_refunded":1}`, 200)
		view("REVIEW")
		sale["operation_id"] = onboardingID(t)
		c.check(t, c.sign(t, "entries/post", sale, 0), 403, "FORBIDDEN", 0)
		var entries, requests, used int
		err := x.f.Admin.QueryRow(t.Context(), `SELECT
            (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1),
            (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1),
            (SELECT sum(used) FROM org_fiscal_usage WHERE org_id=$1)`, c.org).Scan(&entries, &requests, &used)
		if err != nil || entries != 1 || requests != 1 || used != 1 {
			t.Fatal("late refund changed settled journal or quota", err)
		}
		return
	}
	if cause == "renewal" {
		advance := func() {
			// Wait for the actual half-open boundary on PostgreSQL, not an estimated delay.
			if _, e := x.f.Admin.Exec(t.Context(), "SELECT pg_sleep(GREATEST(0,$1::bigint-extract(epoch FROM clock_timestamp())))", end); e != nil {
				t.Fatal(e)
			}
			// B-BR-FIS-112. The paid term continues while its renewal is
			// incomplete. Only complete evidence starts the next meter.
			view("GRACE")
			now, end = end, end+30*86400
			next := strings.NewReplacer("in_one", "in_two", "inpay_one", "inpay_two", "pi_one", "pi_two", "subscription_create", "subscription_cycle")
			deliver("sub2", "customer.subscription.updated", next.Replace(subscription()), 200)
			deliver("invoice2", "invoice.paid", next.Replace(invoice()), 200)
			view("GRACE")
			x.clients(t, 1, true)
			deliver("pay2", "invoice_payment.paid", next.Replace(payment), 200)
			view("ACTIVE")
		}
		x.testRenewal(t, advance)
		return
	}
	if cause == "movements" {
		x.testMachineMovements(t)
		return
	}
	if cause == "expenses" {
		x.testExpenses(t)
		return
	}
	if cause == "everyday" {
		x.testEverydayClients(t)
		return
	}
	if cause == "establishments" {
		x.testEstablishmentClients(t)
		return
	}
	if cause == "stock_lookup" {
		x.testStockLookup(t)
		return
	}
	if cause == "stock" {
		x.testStockHistory(t)
		return
	}
	if cause == "mandate" {
		x.testFiscalMandate(t)
		return
	}
	if cause == "activity_volume" {
		x.testFiscalVolume(t)
		return
	}
	if cause == "activity_upgrade" {
		x.testFiscalActivityUpgrade(t)
		return
	}
	if cause == "activity" {
		x.testFiscalActivity(t)
		return
	}
	if cause == "read_slots" {
		x.testReadSlots(t)
		return
	}
	if cause == "offhost" {
		x.testOffHostSource(t)
		return
	}
	if cause == "status" {
		x.testOperationStatus(t)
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
