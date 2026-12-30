package adapters

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

func sampleConfig() Config {
	return Config{WebhookSecret: "whsec_" + "synthetic_market_signature", SecretKey: "synthetic-restricted", PriceID: "price_month", PortalConfigID: "bpc_month", Sales: true}
}
func sampleEvent(eventID, kind, obj string, at int64) []byte {
	return []byte(fmt.Sprintf(`{"id":"evt_%s","type":%q,"api_version":%q,"created":%d,"object":"event","livemode":false,"data":{"object":%s}}`, eventID, kind, stripe.APIVersion, at, obj))
}

func deliver(s *Service, payload []byte, secret string, stamp time.Time) int {
	req := httptest.NewRequest(http.MethodPost, "/v1/market/pro/webhook", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret, Timestamp: stamp}).Header)
	w := httptest.NewRecorder()
	s.Webhook(w, req)
	return w.Code
}

func TestSignatureScopeAndFreshness(t *testing.T) {
	cfg := sampleConfig()
	s := &Service{cfg: cfg}
	now := time.Now()
	body := sampleEvent("x", "invoice.paid", `{"id":"in_other","object":"invoice","livemode":false,"parent":{"subscription_details":{"metadata":{"app":"elsewhere"}}}}`, now.Unix())
	for _, tc := range []struct {
		body   []byte
		secret string
		stamp  time.Time
		want   int
	}{
		{body, cfg.WebhookSecret, now, 200},
		{body, "different", now, 400},
		{body, cfg.WebhookSecret, now.Add(-6 * time.Minute), 400},
		{body, cfg.WebhookSecret, now.Add(6 * time.Minute), 400},
		{bytes.Replace(body, []byte("false"), []byte("true"), 1), cfg.WebhookSecret, now, 400},
		{bytes.Replace(body, []byte(stripe.APIVersion), []byte("2019-08-10"), 1), cfg.WebhookSecret, now, 400},
		{bytes.Repeat([]byte("z"), 1<<20+1), cfg.WebhookSecret, now, 413},
	} {
		if got := deliver(s, tc.body, tc.secret, tc.stamp); got != tc.want {
			t.Fatalf("HTTP %d want %d", got, tc.want)
		}
	}
}

const testScope = `"metadata":{"app":"abastevo","abastevo_billing_scope":"market_pro"}`

func completion(reference string) string {
	return fmt.Sprintf(`{"object":"checkout.session","id":"cs_test_buy","payment_status":"paid","mode":"subscription","livemode":false,"status":"complete","customer":"cus_buy","invoice":"in_start","amount_total":4990,"currency":"brl","subscription":"sub_buy","client_reference_id":%q,"payment_method_types":["card"],%s}`, reference, testScope)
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

func TestMalformedMarketEvidence(t *testing.T) {
	s := New(nil, sampleConfig())
	reference := "market_pro_3db94e95-594a-43fc-86d4-10c14b9d13c9"
	now := time.Now()
	for _, tc := range []struct{ kind, body string }{
		{"checkout.session.completed", completion("pauta_3db94e95-594a-43fc-86d4-10c14b9d13c9")},
		{"checkout.session.completed", strings.Replace(completion(reference), "4990", "99", 1)},
		{"customer.subscription.updated", strings.Replace(sub("active", false), "price_month", "price_pauta", 1)},
		{"customer.subscription.created", strings.Replace(sub("active", false), "month\",\"interval_count", "year\",\"interval_count", 1)},
		{"invoice.paid", strings.Replace(invoice("start", 1, 201), "4990", "4900", 1)},
		{"invoice.paid", invoice("start", 1, 45*86400)},
	} {
		if got := deliver(s, sampleEvent("wrong", tc.kind, tc.body, now.Unix()), s.cfg.WebhookSecret, now); got != 400 {
			t.Errorf("%s: %d", tc.kind, got)
		}
	}
	if got := deliver(s, sampleEvent("pauta", "customer.subscription.created", strings.Replace(sub("active", false), scope, "pauta", 1), now.Unix()), s.cfg.WebhookSecret, now); got != 200 {
		t.Fatal("other product")
	}
}

func TestWebhookRefusesAmbiguousJSONAndUsesOriginalSignature(t *testing.T) {
	s := New(nil, sampleConfig())
	now := time.Now()
	other := sampleEvent("other", "invoice.paid", `{"id":"in_other","object":"invoice","livemode":false}`, now.Unix())
	for _, pair := range [][2]string{
		{`"id":"evt_other"`, `"id":"duplicate","id":"evt_other"`},
		{`"id":"in_other"`, `"ID":"duplicate","id":"in_other"`},
		{`"id":"in_other"`, `"\u0069d":"duplicate","id":"in_other"`},
		{`"object":"event"`, `"pending_webhooks":1,"pending_webhooks":2,"object":"event"`},
		{`"object":"event"`, `"pending_webhooks":-1,"object":"event"`},
		{`"object":"event"`, `"ignored":"\ud800","object":"event"`},
	} {
		changed := bytes.Replace(other, []byte(pair[0]), []byte(pair[1]), 1)
		if got := deliver(s, changed, s.cfg.WebhookSecret, now); got != 400 {
			t.Errorf("accepted ambiguous signed field %s, status=%d", pair[1], got)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/market/pro/webhook", bytes.NewReader(append([]byte(" "), other...)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: other, Secret: s.cfg.WebhookSecret, Timestamp: now}).Header)
	w := httptest.NewRecorder()
	s.Webhook(w, request)
	if w.Code != 400 {
		t.Fatal("verified normalized payload instead of signed bytes")
	}
}

func TestReceiptPreservesSignedValues(t *testing.T) {
	a, err := receiptDigest([]byte(`{"description":"🚗","pending_webhooks":2,"data":{"value":9007199254740993,"text":"\\ud800"}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := receiptDigest([]byte(` { "data": {"text":"\\ud800","value":9007199254740993},"description":"\ud83d\ude97"} `))
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("equivalent strings or ordering changed receipt", err)
	}
	for _, raw := range []string{`{"pending_webhooks":null}`, `{"x":"\udf00"}`, `{"x":"\ud900\u0041"}`, `{"x":"` + string([]byte{0xff}) + `"}`, `{"x":[{"id":"one","id":"two"}]}`, `{}{}`} {
		if _, err := receiptDigest([]byte(raw)); err == nil {
			t.Error("ambiguous content")
		}
	}
}
