package domain

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractOfferQuote(t *testing.T) {
	type in struct {
		Price                                 int64
		Sale, Enterprise, Known, Feature, BRL bool
		On, Off                               []string
		Capabilities                          int
		Channel, Term                         string
		Claim                                 *int64
		Now                                   int64
	}
	type out struct {
		Refused, Channel string
		Amount, Stop     int64
		Capabilities     int
	}
	leancontract.Replay(t, "coins/offer-quote", func(c in) out {
		offer := Offer{ID: "synthetic.monthly", Family: "synthetic", Term: TermMonthly, Price: BRL(c.Price),
			Channels: map[Channel]bool{}, SaleEnabled: c.Sale, Enterprise: c.Enterprise}
		for _, name := range c.On {
			offer.Channels[Channel(name)] = true
		}
		for _, name := range c.Off {
			offer.Channels[Channel(name)] = false
		}
		for i := range c.Capabilities {
			offer.Capabilities = append(offer.Capabilities, fmt.Sprintf("capability.%d", i))
		}
		catalog, err := NewCatalog("synthetic-v1", offer)
		if err != nil {
			return out{Refused: "catalog"}
		}
		request := QuoteRequest{OfferID: offer.ID, Channel: Channel(c.Channel), Term: Term(c.Term)}
		if !c.Known {
			request.OfferID = "synthetic.other"
		}
		if c.Feature {
			request.Feature = "discount"
		}
		if c.Claim != nil {
			request.Amount = &Money{Centavos: *c.Claim, Currency: "USD"}
			if c.BRL {
				request.Amount.Currency = CurrencyBRL
			}
		}
		quote, err := catalog.Quote(request, time.Unix(c.Now, 0))
		for name, known := range map[string]error{"invalid": ErrInvalid, "unknown": ErrUnknownOffer,
			"disabled": ErrSaleDisabled, "unresolved": ErrPriceUnresolved, "channel": ErrChannelUnsupported,
			"term": ErrTermUnsupported, "feature": ErrFeatureUnsupported, "amount": ErrAmountMismatch} {
			if errors.Is(err, known) {
				return out{Refused: name}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if quote.CatalogVersion != "synthetic-v1" || quote.OfferID != offer.ID || quote.Term != TermMonthly ||
			quote.Amount.Currency != CurrencyBRL || !sameStringSet(quote.Capabilities, offer.Capabilities) {
			t.Fatalf("the quote is not the offer of the catalog: %+v", quote)
		}
		return out{Amount: quote.Amount.Centavos, Channel: string(quote.Channel), Capabilities: len(quote.Capabilities),
			Stop: quote.ExpiresAt.Unix()}
	})
}
