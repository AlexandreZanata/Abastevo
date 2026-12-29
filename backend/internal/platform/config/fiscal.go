package config

import (
	"errors"
	"regexp"
	"strings"
)

// FiscalConfig uses Payment Links on a dedicated Stripe sandbox. No merchant
// key belongs on this API. Sales and maintenance have independent switches.
type FiscalConfig struct {
	Mode   string
	Sales  bool
	Portal string
	Secret string `json:"-"`
	Offers map[string]CommercialStripeOffer
}

func (FiscalConfig) String() string     { return "[fiscal configuration]" }
func (v FiscalConfig) GoString() string { return v.String() }
func loadFiscal(getenv func(string) (string, bool), cfg Config) (FiscalConfig, error) {
	read := func(s string) string { v, _ := getenv("ANPFUEL_FISCAL_" + s); return strings.TrimSpace(v) }
	bad := errors.New("fiscal beta needs isolated development, dedicated test links and webhook")
	c := FiscalConfig{Mode: read("MODE"), Portal: read("PORTAL_URL"), Secret: read("WEBHOOK_SECRET"), Offers: make(map[string]CommercialStripeOffer)}
	switch read("SALES") {
	case "true":
		c.Sales = true
	case "", "false":
	default:
		return FiscalConfig{}, bad
	}
	for _, p := range []string{"STARTER", "BUSINESS", "SCALE"} {
		o := CommercialStripeOffer{PriceID: read(p + "_PRICE_ID"), PaymentLinkID: read(p + "_LINK_ID"), PaymentLinkURL: read(p + "_LINK_URL")}
		if !o.empty() {
			c.Offers[p] = o
		}
	}
	if c.Mode == "" && !c.Sales && c.Portal == "" && c.Secret == "" && len(c.Offers) == 0 {
		return FiscalConfig{}, nil
	}
	token := regexp.MustCompile("^[A-Za-z0-9_]+$")
	valid := func(v, prefix string) bool {
		return strings.HasPrefix(v, prefix) && len(v) <= 255 && token.MatchString(v[len(prefix):])
	}
	if c.Mode != "test" || cfg.Env != EnvDevelopment || !cfg.EnterpriseEnabled || len(c.Offers) != 3 ||
		!valid(c.Portal, "https://billing.stripe.com/p/login/test_") || !valid(c.Secret, "whsec_") || len(c.Secret) < 20 ||
		c.Secret == cfg.Revendas.WebhookSecret || c.Secret == cfg.Pauta.WebhookSecret || c.Secret == cfg.CommercialAPI.StripeWebhookSecret {
		return FiscalConfig{}, bad
	}
	seen := map[string]bool{}
	for _, original := range []CommercialStripeOffer{cfg.CommercialAPI.Starter, cfg.CommercialAPI.Business, cfg.CommercialAPI.Scale,
		{PriceID: cfg.Pauta.PriceID, PaymentLinkID: cfg.Pauta.PaymentLinkID, PaymentLinkURL: cfg.Pauta.PaymentLinkURL},
		{PriceID: cfg.Revendas.PriceID, PaymentLinkID: cfg.Revendas.PaymentLinkID, PaymentLinkURL: cfg.Revendas.PaymentLinkURL}} {
		seen[original.PriceID], seen[original.PaymentLinkID], seen[original.PaymentLinkURL] = true, true, true
	}
	for _, o := range c.Offers {
		if !valid(o.PriceID, "price_") || !valid(o.PaymentLinkID, "plink_") || !valid(o.PaymentLinkURL, "https://buy.stripe.com/test_") || seen[o.PriceID] || seen[o.PaymentLinkID] || seen[o.PaymentLinkURL] {
			return FiscalConfig{}, bad
		}
		seen[o.PriceID], seen[o.PaymentLinkID], seen[o.PaymentLinkURL] = true, true, true
	}
	return c, nil
}
