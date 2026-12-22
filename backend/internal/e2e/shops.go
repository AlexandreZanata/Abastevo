package e2e

import (
	"net/http"
	"strings"
)

// customer is an account on one of the two pages that sell a subscription.
type customer struct {
	*Account
	product string
}

func newCustomer(t T, target *Target, product string) customer {
	t.Helper()
	c := customer{NewAccount(t, target, "company_web"), product}
	c.Header.Set("Origin", shopOrigin)
	return c
}

func (c customer) call(operation string, more Body) Answer {
	c.t.Helper()
	return c.Post("/v1/"+c.product+"/"+operation, c.Session().With(more))
}

func (c customer) refused(operation string, more Body, status int) {
	c.t.Helper()
	c.call(operation, more).Refused(status, c.product+".refused")
}

// leave deletes the account, which the open renewal must stop first: a deleted
// account could no longer cancel a charge.
func (c customer) leave(sale Sale) {
	c.t.Helper()
	c.Post("/v1/accounts/deletion", c.Session()).Refused(http.StatusConflict, "account."+c.product+"_renewal")
	sale.Deliver(c.Client, sale.Ended())
	c.Post("/v1/accounts/deletion", c.Session()).Want(http.StatusOK).Is("status", "deleted")
	c.refused("status", nil, http.StatusUnauthorized)
}

// revendas is a car dealer who buys the subscription and sends a buyer the
// comparison of two cars.
func revendas(t T, target *Target) {
	shop := target.Stack.Revendas
	c := newCustomer(t, target, "revendas")
	c.Get("/v1/revendas/catalog").Want(http.StatusOK).Is("sales", true, "amount_centavos", shop.Amount)
	proposal := Body{"brand": "Ensaio Autos", "consent": true, "comparison": Body{"km": 1500, "years": 5,
		"a": Body{"name": "Hatch 1.0", "fuel": "gasolina", "price": 599, "efficiency": 1340},
		"b": Body{"name": "Sedan 2.0", "fuel": "etanol", "price": 399, "efficiency": 850}}}
	c.call("status", nil).Want(http.StatusOK).Is("active", false, "state", "none")
	c.refused("proposals", proposal, http.StatusForbidden)
	c.refused("portal", nil, http.StatusConflict)

	sale := shop.NewSale(t, c.call("checkout", nil).Want(http.StatusOK).Text("url"))
	sale.DeliverForged(c.Client, sale.Paid()[2])
	c.refused("proposals", proposal, http.StatusForbidden)
	sale.Deliver(c.Client, sale.Paid()...)
	c.call("status", nil).Want(http.StatusOK).Is("active", true, "state", "active", "can_manage", true, "proposals", []any{})
	c.call("portal", nil).Want(http.StatusOK).Is("url", "https://billing.stripe.com/p/login/test_revendas")

	made := c.call("proposals", proposal).Want(http.StatusOK).Is("brand", "Ensaio Autos")
	id := made.Text("id")
	made.Is("url", "https://abastevo.com.br/revendas/?p="+id)
	c.refused("proposals", proposal.With(Body{"brand": "Outra Marca"}), http.StatusConflict)
	c.refused("proposals", proposal.With(Body{"consent": false}), http.StatusBadRequest)

	// The buyer opens the link without an account and learns nothing about it.
	buyer := NewClient(t, target)
	page := buyer.Get("/v1/revendas/proposals/"+id).Want(http.StatusOK).Is("brand", "Ensaio Autos", "comparison.km", 1500, "comparison.a.price", 599, "comparison.b.name", "Sedan 2.0")
	if strings.Contains(string(page.Raw), c.ID) || page.Header.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("the public link shows the seller's account or may be indexed: %s", page.Raw)
	}

	// A second dealer pays with the events in reverse order, and cannot remove
	// the first one's link: the answer is that of an unknown link, and the link
	// stays.
	other := newCustomer(t, target, "revendas")
	second := shop.NewSale(t, other.call("checkout", nil).Want(http.StatusOK).Text("url"))
	second.Deliver(other.Client, Reversed(second.Paid())...)
	other.call("status", nil).Want(http.StatusOK).Is("active", true, "state", "active", "proposals", []any{})
	other.call("revoke", Body{"id": id}).Want(http.StatusNoContent)
	buyer.Get("/v1/revendas/proposals/" + id).Want(http.StatusOK)

	c.call("revoke", Body{"id": id}).Want(http.StatusNoContent)
	buyer.Get("/v1/revendas/proposals/"+id).Refused(http.StatusNotFound, "revendas.refused")
	sale.Deliver(c.Client, sale.Refunded())
	c.call("status", nil).Want(http.StatusOK).Is("active", false)
	c.refused("proposals", proposal, http.StatusForbidden)
	c.leave(sale)
}

// pauta is a newsroom that buys the weekly story about its city.
func pauta(t T, target *Target) {
	shop := target.Stack.Pauta
	c := newCustomer(t, target, "pauta")
	c.Get("/v1/pauta/catalog").Want(http.StatusOK).Is("sales", true, "amount_centavos", shop.Amount, "affiliates", false,
		"cities.0.id", cityCuiaba, "cities.0.name", "Cuiabá", "cities.0.count", 6, "cities.0.min_milli", 5790, "cities.0.max_milli", 6290, "cities.0.revision", currentRevision)
	edition := Body{"city": cityCuiaba, "revision": currentRevision, "brand": "Rádio Ensaio", "liters": 50}
	c.refused("edition", edition, http.StatusForbidden)
	c.refused("checkout", Body{"code": "partner"}, http.StatusBadRequest)

	sale := shop.NewSale(t, c.call("checkout", Body{"code": ""}).Want(http.StatusOK).Text("url"))
	sale.DeliverForged(c.Client, sale.Paid()[2])
	c.refused("edition", edition, http.StatusForbidden)
	sale.Deliver(c.Client, sale.Paid()...)
	c.call("status", nil).Want(http.StatusOK).Is("active", true, "state", "active", "can_manage", true, "cities", []any{})
	c.call("portal", nil).Want(http.StatusOK).Is("url", "https://billing.stripe.com/p/login/test_pauta")

	// 50 litres cost from R$ 289,50 to R$ 314,50.
	story := c.call("edition", edition).Want(http.StatusOK).Is("brand", "Rádio Ensaio", "liters", 50, "city.count", 6)
	for _, words := range []string{"R$ 5,79", "R$ 6,29", "R$ 289,50", "R$ 314,50", "R$ 25,00", "Cuiabá", "ANP", Today().AddDate(0, 0, -9).Format("02/01/2006")} {
		if !strings.Contains(story.Text("article"), words) {
			t.Errorf("the story does not say %q: %s", words, story.Text("article"))
		}
	}
	c.call("status", nil).Want(http.StatusOK).Is("brand", "Rádio Ensaio", "cities.0", cityCuiaba)
	c.refused("edition", edition.With(Body{"brand": "Outro Jornal"}), http.StatusConflict)
	c.refused("edition", edition.With(Body{"revision": "c0000000-0000-4000-8000-000000000004"}), http.StatusConflict)
	c.refused("edition", edition.With(Body{"liters": 101}), http.StatusBadRequest)

	other := newCustomer(t, target, "pauta")
	second := shop.NewSale(t, other.call("checkout", Body{"code": ""}).Want(http.StatusOK).Text("url"))
	other.call("status", nil).Want(http.StatusOK).Is("active", false, "brand", "")
	second.Deliver(other.Client, Reversed(second.Paid())...)
	other.call("status", nil).Want(http.StatusOK).Is("active", true, "state", "active", "brand", "")

	sale.Deliver(c.Client, sale.Refunded())
	c.call("status", nil).Want(http.StatusOK).Is("active", false)
	c.refused("edition", edition, http.StatusForbidden)
	c.leave(sale)
}
