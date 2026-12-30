package adapters

import "testing"

func TestHostedSessions(t *testing.T) {
	for _, raw := range []string{"http://checkout.stripe.com/c/pay/cs_test", "https://checkout.stripe.com.invalid/c/pay/cs_test", "https://x@checkout.stripe.com/c/pay/cs_test", "https://checkout.stripe.com/c/pay/cs_test_other", "https://checkout.stripe.com/c/pay/cs_test/../other"} {
		if hosted(raw, "checkout.stripe.com", "/c/pay/cs_test") {
			t.Fatal("wrong Checkout destination")
		}
	}
	if !hosted("https://checkout.stripe.com/c/pay/cs_test#signed", "checkout.stripe.com", "/c/pay/cs_test") {
		t.Fatal("checkout")
	}
	if !hosted("https://billing.stripe.com/p/session?secret=synthetic", "billing.stripe.com", "/p/session") {
		t.Fatal("portal")
	}
	if hosted("https://billing.stripe.com/p/session/other/redirect", "billing.stripe.com", "/p/session") {
		t.Fatal("not a session")
	}
}
