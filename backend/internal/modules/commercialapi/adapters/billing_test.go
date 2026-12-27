package adapters

import (
	"errors"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

// BR-API-011: a price or a link names one plan. Billing does not start when two
// plans share one, because a payment would no longer say what was bought.
func TestBillingServiceRefusesTwoPlansWithOneOffer(t *testing.T) {
	offers := map[string]BillingOffer{}
	for _, code := range []string{domain.PlanStarter, domain.PlanBusiness, domain.PlanScale} {
		plan, err := domain.LookupPlan(code)
		if err != nil {
			t.Fatal(err)
		}
		offers[code] = BillingOffer{PlanCode: code, PriceCentavos: plan.PriceCentavos, PriceID: "price_" + code, PaymentLinkID: "plink_" + code, PaymentLinkURL: "https://buy.stripe.com/test_" + code}
	}
	start := func(change func(*BillingOffer)) error {
		changed := maps.Clone(offers)
		scale := changed[domain.PlanScale]
		change(&scale)
		changed[domain.PlanScale] = scale
		_, err := NewBillingService(&pgxpool.Pool{}, BillingConfig{WebhookSecret: "whsec_test_secret_1234567890", PortalURL: "https://billing.stripe.com/p/login/test_portal", Offers: changed}, nil)
		return err
	}
	if err := start(func(*BillingOffer) {}); err != nil {
		t.Fatalf("three separate offers: %v", err)
	}
	starter := offers[domain.PlanStarter]
	for name, change := range map[string]func(*BillingOffer){
		"price":    func(o *BillingOffer) { o.PriceID = starter.PriceID },
		"link":     func(o *BillingOffer) { o.PaymentLinkID = starter.PaymentLinkID },
		"link URL": func(o *BillingOffer) { o.PaymentLinkURL = starter.PaymentLinkURL },
	} {
		if err := start(change); !errors.Is(err, ErrUnavailable) {
			t.Errorf("shared %s: %v", name, err)
		}
	}
}
