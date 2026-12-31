package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractStoreChannel(t *testing.T) {
	type in struct {
		Apple                              bool
		Mode                               string
		Provider, Tokens, Binding, Package bool
		Products                           int
		Valid, Tester, Reviewer, Bound     bool
		WellFormed                         bool `json:"well_formed"`
		ThisShop                           bool `json:"this_shop"`
	}
	type out struct {
		Public, Owner bool
		Purchase      string
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "coins/store-channel", func(c in) out {
		front, _, play, apple := storefrontFixture(now)
		service, shop, other, asked := front.Services[0], domain.ProviderPlay, domain.ProviderAppStore, play
		if c.Apple {
			service, shop, other, asked = front.Services[1], domain.ProviderAppStore, domain.ProviderPlay, apple
		}
		service.Environment, service.PlayTestAccounts, service.Catalog = c.Mode, nil, nil
		if c.Tester {
			service.PlayTestAccounts = map[string]struct{}{owner.AccountID: {}}
		}
		if c.Reviewer {
			service.SandboxAccounts = map[string]struct{}{owner.AccountID: {}}
		}
		for range c.Products {
			service.Catalog = append(service.Catalog, Product{ProductID: "plan", PlanIDs: []string{"monthly"}})
		}
		if !c.Provider {
			service.Provider = nil
		}
		if !c.Tokens {
			service.Tokens = nil
		}
		service.AccountBinding = nil
		if c.Binding {
			service.AccountBinding = func(string) string {
				if c.Bound {
					return "binding"
				}
				return ""
			}
		}
		if !c.Package {
			service.PackageName = ""
		}
		principal := owner
		if !c.Valid {
			principal.AccountID = "not-an-account"
		}
		command := Command{
			OperationID: "55555555-5555-4555-8555-555555555555", Token: "token", Kind: "verify", Provider: shop,
		}
		if !c.WellFormed {
			command.Kind = "take"
		}
		if !c.ThisShop {
			command.Provider = other
		}
		var got out
		_, got.Public = service.PublicOffer()
		_, got.Owner = service.Offer(principal)
		_, err := service.Admit(context.Background(), principal, command)
		switch {
		case errors.Is(err, domain.ErrUnauthorized):
			got.Purchase = "unauthorized"
		case errors.Is(err, domain.ErrInvalid):
			got.Purchase = "invalid"
		case errors.Is(err, domain.ErrUnavailable):
			got.Purchase = "unavailable"
		case errors.Is(err, domain.ErrDenied):
			got.Purchase = "denied"
		case err != nil || asked.calls != 1:
			t.Errorf("%+v: %d calls, %v", c, asked.calls, err)
		case asked.sandbox[0]:
			got.Purchase = "asked with the sandbox"
		default:
			got.Purchase = "asked"
		}
		if err != nil && asked.calls != 0 {
			t.Errorf("%+v: a refused command reached the store", c)
		}
		return got
	})
}
