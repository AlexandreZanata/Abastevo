package config

import (
	"strings"
	"testing"
)

func TestRevendasSwitchesRequireExplicitSeparateCredentials(t *testing.T) {
	env := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	cfg, e := loadRevendas(lookup)
	if e != nil || cfg.Mode != "" || cfg.Sales {
		t.Fatal("unsafe defaults")
	}
	for _, k := range []string{"SALES", "MODE", "WEBHOOK_SECRET", "PORTAL_URL"} {
		env["ANPFUEL_REVENDAS_"+k] = "true"
		if _, err := loadRevendas(lookup); err == nil {
			t.Fatal(k)
		}
		delete(env, "ANPFUEL_REVENDAS_"+k)
	}
	for _, k := range []string{"PRICE_ID", "LINK_ID", "LINK_URL", "PORTAL_URL", "WEBHOOK_SECRET"} {
		env["ANPFUEL_REVENDAS_"+k] = "synthetic-payment-setting"
	}
	env["ANPFUEL_REVENDAS_MODE"] = "test"
	cfg, e = loadRevendas(lookup)
	if e != nil || cfg.Sales {
		t.Fatal("settings enabled a sale")
	}
	env["ANPFUEL_REVENDAS_SALES"] = "true"
	cfg, e = loadRevendas(lookup)
	if e != nil || !cfg.Sales {
		t.Fatal("independent switches")
	}
	if strings.Contains((Config{Revendas: cfg}).LogValue().String(), "synthetic-payment-setting") {
		t.Fatal("settings leak")
	}
}
