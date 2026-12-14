//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

func TestPersonalStripeCatalogConcurrentCheckoutAndMaintenance(t *testing.T) {
	pool := freshDB(t)
	owner := seedOwner(t, pool)
	store := NewStore(pool)
	cfg := config.PaymentsConfig{
		CatalogVersion: domain.CatalogV1, ReturnOrigin: "https://app.example.invalid",
		Stripe: config.StripePaymentConfig{
			Mode: "test", ExpectedMode: "test", MaintenanceEnabled: true, NewSalesEnabled: true, Configured: true,
			MerchantID: "acct_synthetic", PriceID: "price_synthetic", PriceCentavos: 1000,
			SecretKey: testStripeKey(), WebhookSecret: "whsec_" + strings.Repeat("w", 32),
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.MapCustomer(ctx, CustomerMapping{AccountID: owner, Provider: domain.ProviderStripe,
		Environment: domain.EnvironmentTest, Merchant: cfg.Stripe.MerchantID, RemoteCustomerID: "cus_synthetic"}); err != nil {
		t.Fatal(err)
	}

	verifying, resume := make(chan struct{}), make(chan struct{})
	var validPrice atomic.Bool
	var creates atomic.Int32
	provider := stripeTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			creates.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cs_test_synthetic", "object": "checkout.session", "mode": "subscription",
				"status": "open", "url": "https://checkout.example.invalid/session",
				"customer": "cus_synthetic", "amount_total": 1000, "currency": "brl", "livemode": false,
			})
			return
		}
		resources := stripeCheckoutResources()
		resources["/v1/customers/cus_synthetic"]["metadata"].(map[string]string)["account_id"] = owner
		if r.URL.Path == "/v1/prices/price_synthetic" && validPrice.Load() {
			select {
			case verifying <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case <-resume:
			case <-ctx.Done():
				return
			}
			resources[r.URL.Path]["unit_amount"] = 1000
			resources[r.URL.Path]["unit_amount_decimal"] = "1000"
		}
		_ = json.NewEncoder(w).Encode(resources[r.URL.Path])
	}))
	provider.Merchant = cfg.Stripe.MerchantID
	service := app.Service{Store: store, Provider: provider, Catalog: cfg.PersonalCatalog(), Config: app.Config{
		Environment: domain.EnvironmentTest, MerchantID: cfg.Stripe.MerchantID, PriceID: cfg.Stripe.PriceID,
		CatalogVersion: cfg.CatalogVersion, ReturnOrigin: cfg.ReturnOrigin, NewSalesEnabled: true,
	}}
	principal := app.Principal{AccountID: owner}
	request := app.StartRequest{OperationID: testID(t), OfferID: domain.PremiumMonthlyID}
	if _, err := service.Start(ctx, principal, request); !errors.Is(err, domain.ErrBinding) || creates.Load() != 0 {
		t.Fatalf("mismatched Price: err=%v creates=%d", err, creates.Load())
	}
	validPrice.Store(true)
	request.OperationID = testID(t)
	var checkout app.Checkout
	done := make(chan error, 1)
	go func() {
		var err error
		checkout, err = service.Start(ctx, principal, request)
		done <- err
	}()
	select {
	case <-verifying:
	case err := <-done:
		t.Fatalf("checkout finished before verification: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := service.Start(ctx, principal, request); !errors.Is(err, domain.ErrBusy) {
		t.Fatalf("parallel checkout not fenced: %v", err)
	}
	close(resume)
	if err := <-done; err != nil || creates.Load() != 1 || count(t, pool, "SELECT count(*) FROM payment_grants") != 0 {
		t.Fatalf("checkout: err=%v creates=%d", err, creates.Load())
	}
	cfg.Stripe.NewSalesEnabled = false
	settlement := app.SettlementService{Store: store, Catalog: cfg.PersonalCatalog()}
	if err := settlement.Settle(ctx, app.SettlementCandidate{
		OrderID: checkout.OrderID, Provider: domain.ProviderStripe, Environment: domain.EnvironmentTest,
		Merchant: provider.Merchant, Channel: domain.ChannelCard, CustomerID: "cus_synthetic",
		RemotePaymentID: "in_synthetic", ProviderStatus: "paid", Amount: domain.BRL(1000), SettledAt: time.Now().UTC(),
	}); err != nil || count(t, pool, "SELECT count(*) FROM payment_grants WHERE account_id=$1", owner) != 1 {
		t.Fatalf("maintenance settlement after stopping sales: %v", err)
	}
}
