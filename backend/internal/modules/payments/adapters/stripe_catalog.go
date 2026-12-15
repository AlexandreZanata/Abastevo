package adapters

import (
	"context"
	"strconv"
	"strings"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/stripe/stripe-go/v87"
)

const stripePersonalScope = "personal"

// Read the account authenticated by the API key. Looking up a caller-provided
// account ID would also succeed for some connected accounts.
func (p *StripeProvider) verifyPersonalMerchant(ctx context.Context, merchant string, environment domain.Environment) error {
	if p.Environment != domain.EnvironmentTest || environment != p.Environment ||
		!strings.HasPrefix(merchant, "acct_") || merchant != p.Merchant {
		return domain.ErrBinding
	}
	account, err := p.Client.V1Accounts.Retrieve(ctx, nil)
	if err != nil {
		return stripeError(err)
	}
	if account == nil || account.Deleted || account.ID != merchant {
		return domain.ErrBinding
	}
	return nil
}

func (p *StripeProvider) verifyPersonalCheckout(ctx context.Context, request app.CheckoutRequest) error {
	order := request.Order
	if order.OfferID != domain.PremiumMonthlyID || order.Family != "premium" ||
		order.CatalogVersion != domain.CatalogV1 || order.Channel != domain.ChannelCard ||
		order.Term != domain.TermMonthly || order.Amount.Positive() != nil || order.State != domain.OrderPending ||
		!domain.ValidID(order.AccountID) || !domain.ValidID(order.ID) ||
		!strings.HasPrefix(request.PriceID, "price_") || !strings.HasPrefix(request.CustomerID, "cus_") {
		return domain.ErrBinding
	}
	if err := p.verifyPersonalMerchant(ctx, request.MerchantID, request.Environment); err != nil {
		return err
	}
	price, err := p.Client.V1Prices.Retrieve(ctx, request.PriceID, &stripe.PriceRetrieveParams{
		Expand: []*string{stripe.String("product")},
	})
	if err != nil {
		return stripeError(err)
	}
	if !personalMonthlyPrice(price, request.PriceID, order.Amount.Centavos) {
		return domain.ErrBinding
	}
	// A cached mapping must still belong to the paying account after a key
	// rotation, a customer deletion or an external metadata change.
	customer, err := p.Client.V1Customers.Retrieve(ctx, request.CustomerID, nil)
	if err != nil {
		return stripeError(err)
	}
	if !personalCustomer(customer, order.AccountID, request.MerchantID, request.Environment) || customer.ID != request.CustomerID {
		return domain.ErrBinding
	}
	return nil
}

func personalMonthlyPrice(price *stripe.Price, priceID string, centavos int64) bool {
	if price == nil || price.ID != priceID || !price.Active || price.Deleted || price.Livemode ||
		price.Currency != stripe.CurrencyBRL || price.UnitAmount != centavos ||
		price.UnitAmountDecimal.String() != strconv.FormatInt(centavos, 10) ||
		price.Type != stripe.PriceTypeRecurring || price.BillingScheme != stripe.PriceBillingSchemePerUnit ||
		price.CustomUnitAmount != nil || price.TransformQuantity != nil ||
		price.Metadata["app"] != "com.abastevo" || price.Metadata["offer_id"] != domain.PremiumMonthlyID ||
		price.Metadata["abastevo_billing_scope"] != stripePersonalScope || !personalMetadata(price.Metadata) {
		return false
	}
	recurring, product := price.Recurring, price.Product
	return recurring != nil && recurring.Interval == stripe.PriceRecurringIntervalMonth &&
		recurring.IntervalCount == 1 && recurring.TrialPeriodDays == 0 &&
		recurring.UsageType == stripe.PriceRecurringUsageTypeLicensed && recurring.Meter == "" &&
		product != nil && product.Active && !product.Deleted && !product.Livemode && product.ID != "" &&
		product.Metadata["app"] == "com.abastevo" && personalMetadata(product.Metadata)
}

func personalCustomer(customer *stripe.Customer, owner, merchant string, environment domain.Environment) bool {
	return customer != nil && customer.ID != "" && !customer.Deleted && !customer.Livemode &&
		customer.Metadata["account_id"] == owner && customer.Metadata["merchant_id"] == merchant &&
		customer.Metadata["environment"] == string(environment) && personalMetadata(customer.Metadata)
}

// Existing personal customers may predate the explicit scope marker.
func personalMetadata(metadata map[string]string) bool {
	scope := metadata["abastevo_billing_scope"]
	return (scope == "" || scope == stripePersonalScope) &&
		metadata["abastevo_organization_id"] == "" && metadata["abastevo_organization_subscription_id"] == ""
}
