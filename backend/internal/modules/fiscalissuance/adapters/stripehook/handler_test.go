package stripehook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const (
	secret          = "whsec_fiscal_fixture_only_for_tests"
	meta            = `{"app":"abastevo","abastevo_billing_scope":"fiscal"}`
	token           = "fiscal_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	checkout        = `{"object":"checkout.session","id":"cs_test_one","livemode":false,"status":"complete","mode":"subscription","payment_status":"paid","payment_method_types":["card"],"payment_link":"plink_a","amount_total":29990,"currency":"brl","client_reference_id":"` + token + `","subscription":"sub_one","invoice":"in_one","customer":"cus_one","metadata":` + meta + `,"customer_details":{"name":"private-marker"}}`
	subscription    = `{"object":"subscription","id":"sub_one","customer":"cus_one","livemode":false,"currency":"brl","collection_method":"charge_automatically","status":"active","latest_invoice":"in_one","metadata":` + meta + `,"items":{"has_more":false,"data":[{"subscription":"sub_one","current_period_start":1800000000,"current_period_end":1802592000,"quantity":1,"price":{"id":"price_a","unit_amount":29990,"currency":"brl","recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}}]}}`
	expiredCheckout = `{"object":"checkout.session","id":"cs_test_two","livemode":false,"status":"expired","mode":"subscription","payment_status":"unpaid","payment_method_types":["card"],"payment_link":"plink_a","amount_total":29990,"currency":"brl","client_reference_id":"` + token + `","subscription":null,"invoice":null,"customer":null,"after_expiration":null,"metadata":` + meta + `,"customer_details":{"name":"private-marker"}}`
	invoice         = `{"object":"invoice","id":"in_one","customer":"cus_one","livemode":false,"currency":"brl","amount_due":29990,"amount_paid":29990,"amount_remaining":0,"amount_paid_off_stripe":0,"status":"paid","status_transitions":{"paid_at":1800000020},"collection_method":"charge_automatically","billing_reason":"subscription_create","parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_one","metadata":` + meta + `}},"lines":{"has_more":false,"data":[{"currency":"brl","quantity":1,"amount":29990,"pricing":{"type":"price_details","price_details":{"price":"price_a"}},"parent":{"type":"subscription_item_details","subscription_item_details":{"subscription":"sub_one","proration":false}},"period":{"start":1800000000,"end":1802592000}}]}}`
	payment         = `{"object":"invoice_payment","id":"inpay_one","livemode":false,"invoice":"in_one","payment":{"type":"payment_intent","payment_intent":"pi_one"},"currency":"brl","amount_paid":29990,"amount_requested":29990,"is_default":true,"status":"paid"}`
	refund          = `{"object":"charge","id":"ch_one","livemode":false,"payment_intent":"pi_one","currency":"brl","amount":29990,"amount_refunded":500}`
	dispute         = `{"object":"dispute","id":"dp_one","livemode":false,"charge":"ch_one","payment_intent":"pi_one","currency":"brl","amount":1200,"status":"needs_response"}`
)

func example(sink func(context.Context, Observation) error) Handler {
	return Handler{Secret: secret, Offers: map[string]Offer{
		"STARTER":  {PriceID: "price_a", LinkID: "plink_a", Amount: 29990},
		"BUSINESS": {PriceID: "price_b", LinkID: "plink_b", Amount: 59990},
		"SCALE":    {PriceID: "price_c", LinkID: "plink_c", Amount: 159990},
	}, Sink: sink}
}

func payload(kind, obj string) []byte {
	return []byte(fmt.Sprintf(`{"id":"evt_one","type":%q,"object":"event","api_version":%q,"created":%d,"livemode":false,"data":{"object":%s}}`, kind, stripe.APIVersion, time.Now().Unix(), obj))
}

func request(body []byte, stamp time.Time) *http.Request {
	r := httptest.NewRequest("POST", "/v1/fiscal/webhook", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret, Timestamp: stamp}).Header)
	return r
}

func deliver(t *testing.T, h Handler, r *http.Request, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() != 0 {
		t.Errorf("got %d want %d or unsafe response", w.Code, want)
	}
}

func TestElevenSandboxEvents(t *testing.T) {
	failed := strings.NewReplacer(`"status":"paid"`, `"status":"open"`, `"amount_paid":29990`, `"amount_paid":0`, `"amount_remaining":0`, `"amount_remaining":29990`, `"paid_at":1800000020`, `"paid_at":null`).Replace(invoice)
	for _, tc := range []struct{ kind, body string }{
		{"checkout.session.completed", checkout},
		{"checkout.session.expired", expiredCheckout},
		{"customer.subscription.created", subscription},
		{"customer.subscription.updated", strings.Replace(subscription, `"active"`, `"past_due","cancel_at_period_end":true`, 1)},
		{"customer.subscription.deleted", strings.Replace(subscription, "active", "canceled", 1)},
		{"invoice.paid", invoice}, {"invoice.payment_failed", failed}, {"invoice_payment.paid", payment},
		{"charge.refunded", refund}, {"charge.dispute.created", dispute}, {"charge.dispute.closed", strings.Replace(dispute, "needs_response", "won", 1)},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var got Observation
			h := example(func(_ context.Context, o Observation) error { got = o; return nil })
			body := payload(tc.kind, tc.body)
			deliver(t, h, request(body, time.Now()), 200)
			// Independent oracle for these ASCII fixtures with small integers.
			var fields map[string]any
			if err := json.Unmarshal(body, &fields); err != nil {
				t.Fatal(err)
			}
			stable, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(stable)
			if got.EventID != "evt_one" || got.Type != tc.kind || got.CreatedUnix <= 0 || !got.Valid || !bytes.Equal(digest[:], got.PayloadHash) {
				t.Fatal("invalid normalized observation")
			}
			if tc.kind == "checkout.session.expired" {
				if got.ClientReference != token || got.Session != "cs_test_two" || got.PaymentLink != "plink_a" || got.Plan != "STARTER" ||
					got.Amount != 29990 || got.Status != "expired" || got.Customer+got.Subscription+got.Invoice+got.PaymentIntent != "" {
					t.Error("wrong expiry")
				}
				return
			}
			if !strings.HasPrefix(tc.kind, "charge.") && (got.Invoice != "in_one" || got.Plan != "STARTER" || got.Amount != 29990) {
				t.Error("missing invoice or plan")
			}
			if !strings.HasPrefix(tc.kind, "charge.") && tc.kind != "invoice_payment.paid" {
				if got.Customer != "cus_one" || got.Subscription != "sub_one" {
					t.Error("subscriber mismatch")
				}
			} else if got.PaymentIntent != "pi_one" {
				t.Error("missing intent")
			}
			switch tc.kind {
			case "checkout.session.completed":
				if got.ClientReference != token || got.Session != "cs_test_one" || got.PaymentLink != "plink_a" {
					t.Error("missing checkout reference")
				}
			case "customer.subscription.updated":
				if !got.Cancelling || got.Status != "past_due" {
					t.Error("missing cancellation")
				}
			case "invoice.paid":
				if !got.Initial || got.PaidUnix != 1800000020 || got.StartUnix != 1800000000 || got.EndUnix != 1802592000 {
					t.Error("wrong paid interval")
				}
			case "charge.refunded":
				if got.Charge != "ch_one" || got.Refunded != 500 {
					t.Error("wrong cumulative refund")
				}
			case "charge.dispute.created", "charge.dispute.closed":
				if got.Disputed != (tc.kind == "charge.dispute.created") || got.Charge != "ch_one" || got.Dispute != "dp_one" {
					t.Error("wrong dispute")
				}
			}
			encoded, _ := json.Marshal(got)
			if tc.kind != "checkout.session.completed" && got.PaymentLink != "" {
				t.Error("link from a non-checkout event")
			}
			if strings.Contains(string(encoded), "private-marker") || strings.Contains(string(encoded), token) || strings.Contains(string(encoded), "cus_one") || strings.Contains(fmt.Sprintf("%+v", got), token) {
				t.Error("leaked checkout data")
			}
		})
	}
}

func TestAuthenticationAndMerchantIsolation(t *testing.T) {
	h := example(func(context.Context, Observation) error {
		t.Error("untrusted or unrelated event reached sink")
		return nil
	})
	now := time.Now()
	body := payload("checkout.session.completed", checkout)
	for _, delta := range []time.Duration{-6 * time.Minute, 6 * time.Minute} {
		deliver(t, h, request(body, now.Add(delta)), 400)
	}
	for _, change := range [][2]string{
		{stripe.APIVersion, "2020-01-01"}, {`"livemode":false`, `"livemode":true`},
		{`"livemode":false,`, ""}, {`"object":"event"`, `"account":"acct_other","object":"event"`},
		{`"object":"event"`, `"context":"acct_other","object":"event"`},
		{`"id":"evt_one"`, `"id":"dupe","id":"evt_one"`},
		{"evt_one", "evt_bad@untrusted.invalid"},
	} {
		deliver(t, h, request(bytes.Replace(body, []byte(change[0]), []byte(change[1]), 1), now), 400)
	}
	for _, obj := range []string{strings.Replace(checkout, "fiscal\"", "revendas\"", 1), strings.Replace(checkout, meta, "{}", 1)} {
		deliver(t, h, request(payload("checkout.session.completed", obj), now), 200)
	}
	deliver(t, h, request(payload("customer.created", `{"livemode":false}`), now), 200)
	deliver(t, h, request(payload("invoice.paid", strings.Replace(invoice, meta, "{}", 1)), now), 200)
	deliver(t, h, request(payload("checkout.session.completed", strings.Replace(checkout, "false", "true", 1)), now), 400)
	deliver(t, h, request(bytes.Repeat([]byte{'x'}, 1<<20+1), now), 413)
	r := request(body, now)
	r.Header.Add("Stripe-Signature", r.Header.Get("Stripe-Signature"))
	deliver(t, h, r, 400)
	r = request(body, now)
	r.Header.Set("Stripe-Signature", r.Header.Get("Stripe-Signature")+fmt.Sprintf(",t=%d", now.Unix()))
	deliver(t, h, r, 400)
	r = request(body, now)
	r.Method = "GET"
	deliver(t, h, r, 405)
	r = request(body, now)
	r.Header.Set("Content-Type", "text/plain")
	deliver(t, h, r, 400)
	h.Secret = secret + "wrong"
	deliver(t, h, request(body, now), 400)
	h.Secret = ""
	deliver(t, h, request(body, now), 503)
}

func TestInvalidScopedEventsNeverAuthorize(t *testing.T) {
	for _, tc := range []struct{ kind, body, old, new string }{
		{"checkout.session.completed", checkout, token, "private-marker"},
		{"checkout.session.completed", checkout, "plink_a", "plink_b"},
		{"checkout.session.completed", checkout, "card", "pix"},
		{"checkout.session.completed", checkout, "29990", "29991"},
		{"customer.subscription.updated", subscription, "price_a", "price_c"},
		{"customer.subscription.created", subscription, "licensed", "metered"},
		{"customer.subscription.deleted", subscription, "active", "active"},
		{"customer.subscription.updated", subscription, "active", "private-marker"},
		{"invoice.paid", invoice, "price_a", "price_b"},
		{"invoice.paid", invoice, "brl", "usd"},
		{"invoice.paid", invoice, `"proration":false`, `"proration":true`},
		{"invoice.paid", invoice, "1802592000", "1800000000"},
		{"invoice.paid", invoice, `"amount_paid_off_stripe":0`, `"amount_paid_off_stripe":1`},
		{"invoice.paid", invoice, `"has_more":false`, `"has_more":true`},
	} {
		var got Observation
		h := example(func(_ context.Context, o Observation) error { got = o; return nil })
		deliver(t, h, request(payload(tc.kind, strings.Replace(tc.body, tc.old, tc.new, 1)), time.Now()), 200)
		if got.Valid || got.Subscription != "sub_one" || got.Type != tc.kind || got.Status == "private-marker" || got.ClientReference == "private-marker" {
			t.Errorf("invalid %s observation for %q", tc.kind, tc.old)
		}
	}
}

func TestSinkRetriesAndConcurrency(t *testing.T) {
	body := payload("invoice_payment.paid", payment)
	for want, err := range map[int]error{409: ErrConflict, 503: errors.New("unavailable")} {
		deliver(t, example(func(context.Context, Observation) error { return err }), request(body, time.Now()), want)
	}
	var count atomic.Int32
	h := example(func(context.Context, Observation) error { count.Add(1); return nil })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { deliver(t, h, request(body, time.Now()), 200) })
	}
	wg.Wait()
	if count.Load() != 8 {
		t.Error("handler must leave durable duplicate detection to sink")
	}
}

func TestRedeliveryIgnoresOnlyDeliveryCountAndEncoding(t *testing.T) {
	var saved []byte
	h := example(func(_ context.Context, o Observation) error {
		if len(saved) == 0 {
			saved = bytes.Clone(o.PayloadHash)
		} else if !bytes.Equal(saved, o.PayloadHash) {
			return ErrConflict
		}
		return nil
	})
	now := time.Now()
	body := payload("invoice_payment.paid", payment)
	first := bytes.Replace(body, []byte("{"), []byte(`{"pending_webhooks":2,`), 1)
	deliver(t, h, request(first, now), http.StatusOK)
	if len(saved) != sha256.Size {
		t.Fatal("missing payment evidence")
	}
	second := bytes.Replace(body, []byte("{"), []byte(`{"pending_webhooks":1,`), 1)
	deliver(t, h, request(second, now), http.StatusOK)
	// Omitted delivery count, different key order and indentation.
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	reordered, err := json.MarshalIndent(fields, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, h, request(reordered, now), http.StatusOK)
	for _, change := range [][2]string{
		{"pi_one", "pi_other"}, {"29990", "59990"}, {"in_one", "in_other"},
		{`"id":"inpay_one"`, `"id":"inpay_one","pending_webhooks":1`},
		{`"id":"inpay_one"`, `"id":"inpay_other"`},
	} {
		different := bytes.ReplaceAll(second, []byte(change[0]), []byte(change[1]))
		deliver(t, h, request(different, now), http.StatusConflict)
	}
	// Changing a delivery-only field still invalidates the raw signature.
	tampered := request(bytes.Clone(first), now)
	tampered.Body = request(second, now).Body
	deliver(t, h, tampered, http.StatusBadRequest)
}
