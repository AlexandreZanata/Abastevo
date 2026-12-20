package adapters

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

func sampleConfig() Config {
	return Config{
		WebhookSecret: "whsec_revendas_fixture_for_local_tests",
		PriceID:       "price_month", PaymentLinkID: "plink_month",
		PaymentLinkURL: "https://buy.stripe.com/test_month",
		PortalURL:      "https://billing.stripe.com/p/login/test_month",
		Sales:          true,
	}
}

func TestRejectMisconfiguredModeOrURL(t *testing.T) {
	cfg := sampleConfig()
	for _, bad := range []func(*Config){
		func(c *Config) { c.Live = true },
		func(c *Config) { c.PortalURL += "?plan=x" },
		func(c *Config) { c.PriceID = "" },
		func(c *Config) { c.WebhookSecret = "" },
		func(c *Config) { c.PaymentLinkURL = "https://buy.stripe.com@example.com/test_month" },
		func(c *Config) { c.PaymentLinkID = "plink_x&y" },
		func(c *Config) { c.PortalURL = "https://billing.stripe.com/p/login/other" },
	} {
		v := cfg
		bad(&v)
		if _, err := New(&pgxpool.Pool{}, v); err == nil {
			t.Fatal("bad config admitted")
		}
	}
	cfg.Live = true
	cfg.PaymentLinkURL = "https://buy.stripe.com/live"
	cfg.PortalURL = "https://billing.stripe.com/p/login/live"
	if _, err := New(&pgxpool.Pool{}, cfg); err != nil {
		t.Fatal(err)
	}
}

func sampleEvent(eventID, kind, obj string, at int64) []byte {
	return []byte(fmt.Sprintf(`{"id":"evt_%s","type":%q,"api_version":%q,"created":%d,"object":"event","livemode":false,"data":{"object":%s}}`, eventID, kind, stripe.APIVersion, at, obj))
}

func deliver(s *Service, payload []byte, secret string, stamp time.Time) int {
	req := httptest.NewRequest(http.MethodPost, "/v1/revendas/webhook", bytes.NewReader(payload))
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

func TestCheckoutReferenceRequiresExactRevendasPrefix(t *testing.T) {
	const id = "f45b0071-688f-48ce-8661-2356d4e09742"
	if value, err := checkoutReference("revendas_" + id); err != nil || value.String() != id {
		t.Fatal("valid Revendas reference rejected")
	}
	for _, raw := range []string{id, "REVENDAS_" + id, "revendas_revendas_" + id, "revendas_", "revendas_" + id + " ", "other_" + id, "revendas_F45b0071-688f-48ce-8661-2356d4e09742"} {
		if value, err := checkoutReference(raw); err == nil || value.Valid {
			t.Fatal("foreign or malformed reference accepted")
		}
	}
}
