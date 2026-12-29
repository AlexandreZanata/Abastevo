package stripehook

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSharedMerchantDoesNotStoreUnrelatedAdjustments(t *testing.T) {
	h := example(func(context.Context, Observation) error { t.Error("unrelated adjustment reached sink"); return nil })
	for _, tc := range []struct{ kind, obj string }{
		{"invoice_payment.paid", strings.ReplaceAll(payment, "29990", "999")},
		{"invoice_payment.paid", strings.Replace(payment, `"is_default":true`, `"is_default":false`, 1)},
		{"invoice_payment.paid", strings.Replace(payment, `"amount_requested":29990`, `"amount_requested":30000`, 1)},
		{"invoice_payment.paid", strings.Replace(payment, "pi_one", "private-marker", 1)},
		{"charge.refunded", strings.Replace(refund, "500", "30000", 1)},
		{"charge.refunded", strings.Replace(refund, "brl", "usd", 1)},
		{"charge.refunded", strings.Replace(refund, `"currency"`, `"metadata":{"abastevo_billing_scope":"pauta"},"currency"`, 1)},
		{"charge.dispute.created", strings.Replace(dispute, "brl", "eur", 1)},
		{"charge.dispute.closed", strings.Replace(dispute, "pi_one", "pi_user@example.invalid", 1)},
		{"charge.dispute.created", strings.Replace(dispute, `"currency"`, `"metadata":{"app":"other"},"currency"`, 1)},
	} {
		t.Run(tc.kind, func(t *testing.T) { deliver(t, h, request(payload(tc.kind, tc.obj), time.Now()), 200) })
	}
}

func TestConfiguredOfferIsolation(t *testing.T) {
	for _, mutate := range []func(*Handler){
		func(h *Handler) { h.Offers = nil },
		func(h *Handler) { h.Sink = nil },
		func(h *Handler) { h.Offers["SCALE"] = Offer{PriceID: "price_c", LinkID: "plink_a", Amount: 159990} },
		func(h *Handler) { h.Offers["STARTER"] = Offer{PriceID: "price_b", LinkID: "plink_a", Amount: 29990} },
		func(h *Handler) { h.Offers["STARTER"] = Offer{PriceID: "price_a", LinkID: "plink_a", Amount: 999} },
		func(h *Handler) {
			h.Offers["OTHER"] = Offer{PriceID: "price_other", LinkID: "plink_other", Amount: 123}
		},
	} {
		h := example(func(context.Context, Observation) error { t.Error("misconfigured handler reached sink"); return nil })
		mutate(&h)
		deliver(t, h, request(payload("checkout.session.completed", checkout), time.Now()), http.StatusServiceUnavailable)
	}
}

func TestOtherPlansAndScopedQuarantine(t *testing.T) {
	for _, tc := range []struct {
		kind, obj, plan string
		valid           bool
	}{
		{"checkout.session.completed", strings.NewReplacer("plink_a", "plink_b", "29990", "59990").Replace(checkout), "BUSINESS", true},
		{"customer.subscription.updated", strings.NewReplacer("price_a", "price_c", "29990", "159990").Replace(subscription), "SCALE", true},
		{"invoice.paid", strings.NewReplacer("price_a", "price_c", "29990", "159990").Replace(invoice), "SCALE", true},
		{"invoice_payment.paid", strings.ReplaceAll(payment, "29990", "59990"), "BUSINESS", true},
		{"charge.dispute.closed", strings.Replace(dispute, "needs_response", "lost", 1), "", true},
		{"charge.refunded", strings.Replace(refund, `"currency"`, `"metadata":`+meta+`,"currency"`, 1), "", true},
		{"charge.refunded", strings.Replace(refund, `"currency":"brl"`, `"metadata":`+meta+`,"currency":"usd"`, 1), "", false},
		{"invoice.paid", strings.Replace(invoice, `"amount_due":29990`, `"amount_due":"private-marker"`, 1), "", false},
	} {
		var got Observation
		h := example(func(_ context.Context, o Observation) error { got = o; return nil })
		deliver(t, h, request(payload(tc.kind, tc.obj), time.Now()), 200)
		if got.Type != tc.kind || got.Valid != tc.valid || got.Plan != tc.plan || tc.kind == "charge.dispute.closed" && !got.Disputed {
			t.Errorf("wrong isolation for %s", tc.kind)
		}
	}
}

func TestSignedBodyIntegrity(t *testing.T) {
	h := example(func(context.Context, Observation) error { t.Error("untrusted request reached sink"); return nil })
	body := payload("checkout.session.completed", checkout)
	r := request(body, time.Now())
	body[0] = ' '
	deliver(t, h, r, 400)
	duplicated := strings.Replace(checkout, `"amount_total":29990`, `"amount_total":100,"amount_total":29990`, 1)
	deliver(t, h, request(payload("checkout.session.completed", duplicated), time.Now()), 400)
	r = request(payload("checkout.session.completed", checkout), time.Now())
	r.Header.Set("Content-Encoding", "gzip")
	deliver(t, h, r, 400)
}

func TestSignatureRotationAndDelayedRedelivery(t *testing.T) {
	var count int
	h := example(func(context.Context, Observation) error { count++; return nil })
	body := payload("checkout.session.completed", checkout)
	// A valid, newly signed redelivery may refer to an older creation time.
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["created"] = time.Now().Add(-48 * time.Hour).Unix()
	body, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	r := request(body, time.Now())
	r.Header.Set("Stripe-Signature", r.Header.Get("Stripe-Signature")+",v1="+strings.Repeat("0", 64))
	deliver(t, h, r, 200)
	if count != 1 {
		t.Fatal("valid rotated signature was lost")
	}
}
