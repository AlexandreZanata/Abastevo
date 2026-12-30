package adapters

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHostedSessions(t *testing.T) {
	for _, raw := range []string{"http://checkout.stripe.com/c/pay/cs_test", "https://checkout.stripe.com.invalid/c/pay/cs_test", "https://x@checkout.stripe.com/c/pay/cs_test", "https://checkout.stripe.com/c/pay/cs_test_other", "https://checkout.stripe.com/c/pay/cs_test/../other"} {
		if hosted(raw, "checkout.stripe.com", "/pay/cs_test") {
			t.Fatal("wrong Checkout destination")
		}
	}
	if !hosted("https://checkout.stripe.com/c/pay/cs_test#signed", "checkout.stripe.com", "/pay/cs_test") {
		t.Fatal("checkout")
	}
	if !hosted("https://billing.stripe.com/p/session?secret=synthetic", "billing.stripe.com", "/p/session") {
		t.Fatal("portal")
	}
	if hosted("https://billing.stripe.com/p/session/other/redirect", "billing.stripe.com", "/p/session") {
		t.Fatal("not a session")
	}
}

type checkoutTransport func(*http.Request) (*http.Response, error)

func (rt checkoutTransport) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }

func TestHostedCardCheckout(t *testing.T) {
	for _, tc := range []struct {
		path string
		ok   bool
	}{
		{"/c/pay/cs_test_checkout", true},
		{"/a/pay/cs_test_checkout", true},
		{"/other/pay/cs_test_checkout", false},
		{"/c/pay/cs_test_other", false},
		{"/c/pay/cs_test_checkout/..", false},
		{"/c/redirect/cs_test_checkout", false},
	} {
		p := newProvider(Config{PriceID: "price_one"})
		p.client.Transport = checkoutTransport(func(r *http.Request) (*http.Response, error) {
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("allowed_payment_method_types[0]") != "card" || r.Form.Has("payment_method_types[0]") {
				t.Fatal("expected the current card-only parameter")
			}
			body := fmt.Sprintf(`{"id":"cs_test_checkout","object":"checkout.session","client_reference_id":"market_pro_example","mode":"subscription","amount_total":4990,"currency":"brl","expires_at":12345,"metadata":{"app":"abastevo","abastevo_billing_scope":"market_pro"},"status":"open","url":"https://checkout.stripe.com%s#hosted","payment_method_types":["card"]}`, tc.path)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		_, _, err := p.checkout(context.Background(), "example", 12345)
		if (err == nil) != tc.ok {
			t.Errorf("unexpected destination outcome for %s", tc.path)
		}
	}
}
