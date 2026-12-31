package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	paymentsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	paydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func TestPersonalStripeWorkerRetainsSettlementPriceWhenSalesStop(t *testing.T) {
	cfg := config.Config{Payments: config.PaymentsConfig{
		CatalogVersion: "pay-catalog-v1",
		Stripe: config.StripePaymentConfig{
			Mode: "test", ExpectedMode: "test", Configured: true, MaintenanceEnabled: true,
			SecretKey: "sk_test_" + strings.Repeat("synthetic", 4), WebhookSecret: "whsec_" + strings.Repeat("w", 32),
			MerchantID: "acct_synthetic", PriceID: "price_synthetic", PriceCentavos: 1625,
		},
	}}
	handler := composePaymentInbox(cfg, nil, time.Now)
	settlement := handler.Router.Settlement.(*paymentsapp.SettlementService)
	offer, found := settlement.Catalog.Offers["premium.monthly"]
	if !found || offer.SaleEnabled || !offer.Price.Equal(paydomain.BRL(1625)) || len(offer.Channels) != 1 ||
		!offer.Channels[paydomain.ChannelCard] || len(handler.Router.Channels) != 1 {
		t.Fatalf("maintenance lost monthly price binding: %+v", settlement.Catalog)
	}
}

func TestPAY19WorkerInboxIsolatedAndFailClosed(t *testing.T) {
	handler := composePaymentInbox(config.Config{}, nil, time.Now)
	if handler.Kind() != "payment-inbox" || handler.Version() != 1 {
		t.Fatalf("handler=%s v%d", handler.Kind(), handler.Version())
	}
	// No configured channels: the wake-up drains nothing and never touches
	// the database.
	if err := handler.Handle(context.Background(), platform.Job{
		Payload: []byte(`{"version":1,"event_id":"evt-synthetic"}`),
	}); err != nil {
		t.Fatalf("empty drain err=%v", err)
	}
	for _, raw := range []string{
		`{"version":2,"event_id":"evt"}`,
		`{"version":1}`,
		`{"version":1,"event_id":""}`,
	} {
		if err := handler.Handle(context.Background(), platform.Job{Payload: []byte(raw)}); err == nil {
			t.Fatalf("invalid envelope accepted: %s", raw)
		}
	}
	if err := handler.Handle(context.Background(), platform.Job{}); !errors.Is(err, paydomain.ErrInvalid) {
		t.Fatalf("empty payload err=%v", err)
	}
}

// B-BR-PAY-19: the retry of a cancellation has the providers that are configured,
// also when nothing is sold any more, and does nothing without one.
func TestBillingExitWorkerHasTheConfiguredProviders(t *testing.T) {
	if empty := composeBillingExits(config.Config{}, nil, time.Now); len(empty.Channels) != 0 {
		t.Fatalf("channels without a provider: %+v", empty.Channels)
	} else if err := empty.Handle(t.Context(), platform.Job{Payload: []byte(`{"version":1}`)}); err != nil {
		t.Fatalf("nothing to drain: %v", err)
	}
	handler := composeBillingExits(config.Config{Payments: config.PaymentsConfig{
		CatalogVersion: "pay-catalog-v1",
		Stripe: config.StripePaymentConfig{
			Mode: "test", ExpectedMode: "test", Configured: true, MaintenanceEnabled: true,
			SecretKey: "sk_test_" + strings.Repeat("synthetic", 4), WebhookSecret: "whsec_" + strings.Repeat("w", 32),
			MerchantID: "acct_synthetic", PriceID: "price_synthetic", PriceCentavos: 1625,
		},
	}}, nil, time.Now)
	exits := handler.Exits.(*paymentsapp.BillingExitService)
	if len(handler.Channels) != 1 || handler.Channels[0].Provider != paydomain.ProviderStripe ||
		handler.Channels[0].Merchant != "acct_synthetic" || exits.Stripe == nil || exits.PixAuto != nil {
		t.Fatalf("channels %+v, stripe %v, pix %v", handler.Channels, exits.Stripe != nil, exits.PixAuto != nil)
	}
}
