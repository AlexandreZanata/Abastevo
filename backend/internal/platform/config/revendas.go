package config

import (
	"errors"
	"strings"
)

// Revendas uses a dedicated Stripe Payment Link webhook, not a merchant API key.
// Sales and webhook maintenance are independent.
type RevendasConfig struct {
	Mode, PriceID, PaymentLinkID, PaymentLinkURL, PortalURL, WebhookSecret string
	Sales                                                                  bool
}

func loadRevendas(getenv func(string) (string, bool)) (RevendasConfig, error) {
	value := func(name string) string { v, _ := getenv("ANPFUEL_REVENDAS_" + name); return strings.TrimSpace(v) }
	flag := func(name string) (bool, error) {
		switch value(name) {
		case "true":
			return true, nil
		case "", "false":
			return false, nil
		default:
			return false, errors.New("invalid ANPFUEL_REVENDAS_" + name)
		}
	}
	var c RevendasConfig
	var err error
	if c.Sales, err = flag("SALES"); err != nil {
		return RevendasConfig{}, err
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
	return RevendasConfig{}, errors.New("revendas payment configuration incomplete")
}
