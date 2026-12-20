package config

import (
	"errors"
	"strings"
)

// Pauta uses a dedicated Stripe Payment Link webhook, not a merchant API key.
// Sales, webhook maintenance and the affiliate switch are independent.
type PautaConfig struct {
	Mode, PriceID, PaymentLinkID, PaymentLinkURL, PortalURL, WebhookSecret string
	Sales, Affiliates                                                      bool
	CookieKey                                                              []byte
}

func loadPauta(getenv func(string) (string, bool)) (PautaConfig, error) {
	value := func(name string) string { v, _ := getenv("ANPFUEL_PAUTA_" + name); return strings.TrimSpace(v) }
	flag := func(name string) (bool, error) {
		switch value(name) {
		case "true":
			return true, nil
		case "", "false":
			return false, nil
		default:
			return false, errors.New("invalid ANPFUEL_PAUTA_" + name)
		}
	}
	var c PautaConfig
	var err error
	if c.Sales, err = flag("SALES"); err != nil {
		return PautaConfig{}, err
	}
	if c.Affiliates, err = flag("AFFILIATES"); err != nil {
		return PautaConfig{}, err
	}
	if c.Affiliates {
		c.CookieKey = []byte(value("COOKIE_KEY"))
		if len(c.CookieKey) < 32 {
			return PautaConfig{}, errors.New("pauta affiliate signing key unavailable")
		}
	}
	c.Mode = value("MODE")
	c.PriceID = value("PRICE_ID")
	c.PaymentLinkID = value("LINK_ID")
	c.PaymentLinkURL = value("LINK_URL")
	c.PortalURL = value("PORTAL_URL")
	c.WebhookSecret = value("WEBHOOK_SECRET")
	switch c.Mode {
	case "":
		if !c.Sales && c.WebhookSecret == "" && c.PriceID == "" && c.PaymentLinkID == "" && c.PaymentLinkURL == "" && c.PortalURL == "" {
			return c, nil
		}
	case "live", "test":
		if c.PriceID != "" && c.PaymentLinkID != "" && c.PaymentLinkURL != "" && c.PortalURL != "" && c.WebhookSecret != "" {
			return c, nil
		}
	}
	return PautaConfig{}, errors.New("pauta payment configuration incomplete")
}
