package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

func stripeCheckoutResources() map[string]map[string]any {
	return map[string]map[string]any{
		"/v1/account": {"object": "account", "id": "acct_synthetic"},
		"/v1/prices/price_synthetic": {
			"object": "price", "id": "price_synthetic", "active": true, "livemode": false,
			"type": "recurring", "currency": "brl", "billing_scheme": "per_unit",
			"unit_amount": 1234, "unit_amount_decimal": "1234",
			"metadata": map[string]string{"app": "com.abastevo", "abastevo_billing_scope": "personal", "offer_id": "premium.monthly"},
			"product": map[string]any{"object": "product", "id": "prod_synthetic", "active": true,
				"livemode": false, "metadata": map[string]string{"app": "com.abastevo"}},
			"recurring": map[string]any{"interval": "month", "interval_count": 1, "usage_type": "licensed"},
		},
		"/v1/customers/cus_synthetic": {
			"object": "customer", "id": "cus_synthetic", "livemode": false,
			"metadata": map[string]string{
				"account_id": "11111111-1111-4111-8111-111111111111", "environment": "test", "merchant_id": "acct_synthetic",
			},
		},
	}
}

// Supply the signed-in merchant's canonical resources before exercising the
// existing POST wire, retry and error fixtures.
func stripeCheckoutHandler(t *testing.T, next http.Handler) http.Handler {
	t.Helper()
	resources := stripeCheckoutResources()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := resources[r.URL.Path]; ok && r.Method == http.MethodGet {
			if r.URL.Path == "/v1/prices/price_synthetic" && r.URL.Query().Get("expand[0]") != "product" {
				t.Error("Price retrieval must expand the Product")
			}
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func stripeCheckoutTestProvider(t *testing.T, handler http.Handler) *StripeProvider {
	t.Helper()
	provider := stripeTestProvider(t, stripeCheckoutHandler(t, handler))
	provider.Merchant = "acct_synthetic"
	return provider
}

func TestStripePersonalCheckoutRejectsLiveAndProviderOutages(t *testing.T) {
	for _, tc := range []struct {
		name        string
		environment domain.Environment
		status      int
		want        error
	}{
		{"live", domain.EnvironmentProduction, 0, domain.ErrBinding},
		{"key revoked", domain.EnvironmentTest, http.StatusForbidden, app.ErrProviderUnauthorized},
		{"unavailable", domain.EnvironmentTest, http.StatusServiceUnavailable, app.ErrAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := stripeTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 0 || r.Method != http.MethodGet || r.URL.Path != "/v1/account" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"message":"synthetic"}}`))
			}))
			provider.Merchant = "acct_synthetic"
			provider.Environment = tc.environment
			order := testOrder(t)
			_, err := provider.CreateCheckout(context.Background(), app.CheckoutRequest{
				Order: order, CustomerID: "cus_synthetic", PriceID: "price_synthetic",
				MerchantID: provider.Merchant, Environment: tc.environment,
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("checkout err=%v want=%v", err, tc.want)
			}
			_, err = provider.EnsureCustomer(context.Background(), app.CustomerRequest{
				AccountID: order.AccountID, MerchantID: provider.Merchant, Environment: tc.environment,
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("customer err=%v want=%v", err, tc.want)
			}
		})
	}
}

func TestStripeCheckoutRefusesUnverifiedOffersBeforeAnyPost(t *testing.T) {
	for _, tc := range []struct {
		name, resource, nested, key string
		value                       any
	}{
		{"other merchant", "merchant", "", "id", "acct_other"},
		{"other Price", "price", "", "id", "price_other"},
		{"inactive Price", "price", "", "active", false},
		{"live Price", "price", "", "livemode", true},
		{"wrong currency", "price", "", "currency", "usd"},
		{"different total", "price", "", "unit_amount", 1235},
		{"fractional centavos", "price", "", "unit_amount_decimal", "1234.25"},
		{"tiers", "price", "", "billing_scheme", "tiered"},
		{"transform", "price", "", "transform_quantity", map[string]any{"divide_by": 2}},
		{"custom amount", "price", "", "custom_unit_amount", map[string]any{"maximum": 1234}},
		{"one time", "price", "", "type", "one_time"},
		{"missing recurring", "price", "", "recurring", nil},
		{"annual", "price", "recurring", "interval", "year"},
		{"three months", "price", "recurring", "interval_count", 3},
		{"usage", "price", "recurring", "usage_type", "metered"},
		{"unapproved trial", "price", "recurring", "trial_period_days", 30},
		{"different offer", "price", "metadata", "offer_id", "premium.yearly"},
		{"company", "price", "metadata", "abastevo_billing_scope", "organization"},
		{"missing scope", "price", "metadata", "abastevo_billing_scope", ""},
		{"other app", "price", "metadata", "app", "other"},
		{"company binding", "price", "metadata", "abastevo_organization_id", "foreign"},
		{"inactive Product", "price", "product", "active", false},
		{"wrong Product", "price", "product", "metadata", map[string]string{"app": "other"}},
		{"live Product", "price", "product", "livemode", true},
		{"missing Product", "price", "", "product", nil},
		{"other customer", "customer", "", "id", "cus_other"},
		{"deleted customer", "customer", "", "deleted", true},
		{"other owner", "customer", "metadata", "account_id", "foreign"},
		{"other merchant binding", "customer", "metadata", "merchant_id", "acct_foreign"},
		{"wrong customer environment", "customer", "metadata", "environment", "production"},
		{"company customer", "customer", "metadata", "abastevo_billing_scope", "organization"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resources := stripeCheckoutResources()
			key := map[string]string{"price": "/v1/prices/price_synthetic", "merchant": "/v1/account", "customer": "/v1/customers/cus_synthetic"}[tc.resource]
			obj := resources[key]
			if tc.nested == "metadata" {
				obj[tc.nested].(map[string]string)[tc.key] = tc.value.(string)
			} else if tc.nested != "" {
				obj[tc.nested].(map[string]any)[tc.key] = tc.value
			} else {
				obj[tc.key] = tc.value
			}
			var writes atomic.Int32
			provider := stripeTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					writes.Add(1)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(resources[r.URL.Path])
			}))
			provider.Merchant = "acct_synthetic"
			_, err := provider.CreateCheckout(context.Background(), app.CheckoutRequest{
				Order: testOrder(t), CustomerID: "cus_synthetic", PriceID: "price_synthetic",
				MerchantID: "acct_synthetic", Environment: domain.EnvironmentTest,
				SuccessURL: "https://app.example.invalid/return", CancelURL: "https://app.example.invalid/cancel",
				IdempotencyKey: "pay:checkout:op_1",
			})
			if !errors.Is(err, domain.ErrBinding) || writes.Load() != 0 {
				t.Fatalf("unverified resource err=%v writes=%d", err, writes.Load())
			}
		})
	}
}
