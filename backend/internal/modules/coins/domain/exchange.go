package domain

import "time"

// Offer is one exchange of the program (B-BR-COIN-16).
type Offer struct {
	ID    string `json:"id"`
	Coins int    `json:"coins"`
	Days  int    `json:"days"`
}

// Time is the Premium time that the offer adds.
func (o Offer) Time() time.Duration { return time.Duration(o.Days) * 24 * time.Hour }

// Offers lists what coins buy under coins-v1.
func Offers() []Offer {
	return []Offer{{ID: OfferWeek, Coins: OfferWeekCoins, Days: OfferWeekDays}}
}

// FindOffer returns the offer with the ID.
func FindOffer(id string) (Offer, bool) {
	for _, offer := range Offers() {
		if offer.ID == id {
			return offer, true
		}
	}
	return Offer{}, false
}

// ExchangeReason explains whether an exchange may happen now.
type ExchangeReason string

const (
	ExchangeOK            ExchangeReason = "ok"
	ExchangeOff           ExchangeReason = "off"
	ExchangeSuspended     ExchangeReason = "suspended"
	ExchangeFirst         ExchangeReason = "first-exchange"
	ExchangeBalance       ExchangeReason = "insufficient-balance"
	ExchangePremiumActive ExchangeReason = "premium-active"
	ExchangeBankFull      ExchangeReason = "premium-bank-full"
)

// ExchangeFacts is what the server reads under the account lock.
type ExchangeFacts struct {
	Balance          int
	AccountCreatedAt time.Time
	CreditedVisits   int
	CreditedDays     int
	// Suspended: the program suspended the account, or community trust blocked
	// the driver.
	Suspended bool
	// OtherPremium: a store, the web, the team or ads give Premium now.
	OtherPremium bool
	// CoinUntil is the current coin-earned end; zero when there is none.
	CoinUntil time.Time
}

// FirstExchangeReady reports B-BR-COIN-15: account age, visits and days.
func (f ExchangeFacts) FirstExchangeReady(now time.Time) bool {
	return !f.AccountCreatedAt.IsZero() && !now.Before(f.AccountCreatedAt.Add(FirstExchangeAge)) &&
		f.CreditedVisits >= FirstExchangeVisits && f.CreditedDays >= FirstExchangeDays
}

// Admit decides whether the offer may be exchanged now (B-BR-COIN-15, -16).
func (o Offer) Admit(f ExchangeFacts, now time.Time) ExchangeReason {
	start := now
	if f.CoinUntil.After(now) {
		start = f.CoinUntil
	}
	switch {
	case f.Suspended:
		return ExchangeSuspended
	case !f.FirstExchangeReady(now):
		return ExchangeFirst
	case f.Balance < o.Coins:
		return ExchangeBalance
	case f.OtherPremium:
		return ExchangePremiumActive
	case start.Add(o.Time()).After(now.Add(PremiumBank)):
		return ExchangeBankFull
	default:
		return ExchangeOK
	}
}
