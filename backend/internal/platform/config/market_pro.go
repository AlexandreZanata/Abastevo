package config

import (
	"errors"
	"regexp"
	"strings"
)

type MarketProConfig struct {
	Mode, PriceID, PortalConfigID, SecretKey, WebhookSecret string
	Sales                                                   bool
}

var providerReference = regexp.MustCompile("^[A-Za-z0-9_]{1,255}$")

func loadMarketPro(getenv func(string) (string, bool)) (MarketProConfig, error) {
	value := func(name string) string { v, _ := getenv("ANPFUEL_MARKET_PRO_" + name); return strings.TrimSpace(v) }
	c := MarketProConfig{Mode: value("MODE"), PriceID: value("PRICE_ID"), PortalConfigID: value("PORTAL_CONFIG_ID"),
		SecretKey: value("SECRET_KEY"), WebhookSecret: value("WEBHOOK_SECRET")}
	switch value("SALES") {
	case "true":
		c.Sales = true
	case "", "false":
	default:
		return MarketProConfig{}, errors.New("invalid ANPFUEL_MARKET_PRO_SALES")
	}
	if c == (MarketProConfig{}) {
		return c, nil
	}
	valid := func(s, prefix string, min int) bool {
		return strings.HasPrefix(s, prefix) && len(s) >= len(prefix)+min && providerReference.MatchString(s)
	}
	if (c.Mode == "live" || c.Mode == "test") && valid(c.PriceID, "price_", 1) && valid(c.PortalConfigID, "bpc_", 1) &&
		valid(c.SecretKey, "rk_"+c.Mode+"_", 16) && valid(c.WebhookSecret, "whsec_", 16) {
		return c, nil
	}
	return MarketProConfig{}, errors.New("invalid Mercado Pro billing configuration")
}
