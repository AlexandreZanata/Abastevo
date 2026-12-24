package domain

import (
	"testing"
	"time"
)

// B-BR-COIN-15, -16.
func TestExchangeAdmission(t *testing.T) {
	now := visitAt
	offer, ok := FindOffer(OfferWeek)
	if !ok || offer.Coins != 100 || offer.Time() != 7*24*time.Hour {
		t.Fatalf("offer %+v", offer)
	}
	if _, ok := FindOffer("premium-1y"); ok {
		t.Fatal("unknown offer found")
	}
	ready := ExchangeFacts{Balance: 100, AccountCreatedAt: now.Add(-FirstExchangeAge), CreditedVisits: 5, CreditedDays: 3}
	for _, tc := range []struct {
		name   string
		change func(*ExchangeFacts)
		want   ExchangeReason
	}{
		{"every limit exactly met", func(*ExchangeFacts) {}, ExchangeOK},
		{"account one second young", func(f *ExchangeFacts) { f.AccountCreatedAt = f.AccountCreatedAt.Add(time.Second) }, ExchangeFirst},
		{"account age unknown", func(f *ExchangeFacts) { f.AccountCreatedAt = time.Time{} }, ExchangeFirst},
		{"four visits", func(f *ExchangeFacts) { f.CreditedVisits = 4 }, ExchangeFirst},
		{"two days", func(f *ExchangeFacts) { f.CreditedDays = 2 }, ExchangeFirst},
		{"99 coins", func(f *ExchangeFacts) { f.Balance = 99 }, ExchangeBalance},
		{"premium from another source", func(f *ExchangeFacts) { f.OtherPremium = true }, ExchangePremiumActive},
		{"suspended", func(f *ExchangeFacts) { f.Suspended = true }, ExchangeSuspended},
		{"bank exactly full", func(f *ExchangeFacts) { f.CoinUntil = now.Add(24 * 24 * time.Hour) }, ExchangeOK},
		{"one second over the bank", func(f *ExchangeFacts) { f.CoinUntil = now.Add(24*24*time.Hour + time.Second) }, ExchangeBankFull},
		{"coin time that ended", func(f *ExchangeFacts) { f.CoinUntil = now.Add(-time.Hour) }, ExchangeOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ready
			tc.change(&f)
			if got := offer.Admit(f, now); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}
