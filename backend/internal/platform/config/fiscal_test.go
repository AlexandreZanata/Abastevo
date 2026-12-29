package config

import (
	"strings"
	"testing"
)

func TestFiscalBetaOnlyIsolatedTestLinks(t *testing.T) {
	e := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := e[strings.TrimPrefix(k, "ANPFUEL_FISCAL_")]; return v, ok }
	active := Config{Env: EnvDevelopment, EnterpriseEnabled: true}
	if cfg, err := loadFiscal(lookup, active); err != nil || cfg.Mode != "" || cfg.Sales {
		t.Fatal("unsafe defaults")
	}
	e["MODE"] = "test"
	e["SALES"] = "true"
	e["WEBHOOK_SECRET"] = "whsec_" + strings.Repeat("s", 32)
	e["PORTAL_URL"] = "https://billing.stripe.com/p/login/test_Test"
	for _, p := range []string{"STARTER", "BUSINESS", "SCALE"} {
		e[p+"_PRICE_ID"] = "price_" + p
		e[p+"_LINK_ID"] = "plink_" + p
		e[p+"_LINK_URL"] = "https://buy.stripe.com/test_" + p
	}
	c, err := loadFiscal(lookup, active)
	if err != nil || !c.Sales || len(c.Offers) != 3 {
		t.Fatal("invalid provider configuration", err)
	}
	for key, value := range map[string]string{"MODE": "live", "SALES": "yes", "PORTAL_URL": "https://billing.stripe.com/p/login/notTest", "STARTER_LINK_URL": "https://buy.stripe.com/test_foo?redirect=other", "BUSINESS_PRICE_ID": e["SCALE_PRICE_ID"], "SCALE_LINK_ID": "", "WEBHOOK_SECRET": "absent"} {
		old := e[key]
		e[key] = value
		if _, err := loadFiscal(lookup, active); err == nil {
			t.Error("accepted", key)
		}
		e[key] = old
	}
	for _, cfg := range []Config{{Env: EnvDevelopment}, {Env: EnvProduction, EnterpriseEnabled: true}, {Env: EnvDevelopment, EnterpriseEnabled: true, Revendas: RevendasConfig{WebhookSecret: e["WEBHOOK_SECRET"]}}} {
		if _, err := loadFiscal(lookup, cfg); err == nil {
			t.Error("accepted unsafe env or shared webhook")
		}
	}
	if strings.Contains((Config{Fiscal: c}).LogValue().String(), c.Secret) {
		t.Fatal("disclosed secret")
	}
}
