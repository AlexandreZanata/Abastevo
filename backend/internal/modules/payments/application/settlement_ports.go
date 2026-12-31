package application

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

var (
	ErrIgnored    = errors.New("payments: event ignored")
	ErrNotSettled = errors.New("payments: event is not a settled payment")
)

type SettlementCandidate struct {
	OrderID              string
	Provider             domain.Provider
	Environment          domain.Environment
	Merchant             string
	Channel              domain.Channel
	CustomerID           string
	RemotePaymentID      string
	RemoteChargeID       string
	RemoteSubscriptionID string
	ProviderStatus       string
	Amount               domain.Money
	SettledAt            time.Time
	// PaidUntil is the end of the month that the provider charged, when it names one.
	PaidUntil time.Time
	// Cycle is set when the provider renewed a card subscription: OrderID is then
	// the purchase that began it, whose month was already paid.
	Cycle *CardCycle
}

// CardCycle names one paid month of a card subscription.
type CardCycle struct {
	SubscriptionID string
	Start          time.Time
}

type SettlementVerifier interface {
	Verify(context.Context, InboxRecord) (SettlementCandidate, error)
}

type CardCycleOrderInput struct {
	// First is the order of the checkout.
	First           domain.Order
	Cycle           CardCycle
	Environment     domain.Environment
	Merchant        string
	RemotePaymentID string
	SettledAt       time.Time
}

type PixAutoCycleOrderInput struct {
	AccountID            string
	OfferID              string
	Family               string
	CatalogVersion       string
	Capabilities         []string
	Amount               domain.Money
	Environment          domain.Environment
	Merchant             string
	RemotePaymentID      string
	RemoteSubscriptionID string
	SettledAt            time.Time
}
