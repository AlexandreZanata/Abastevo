package config

import (
	"strings"
	"testing"
)

func TestPautaSwitchesRequireExplicitSeparateCredentials(t *testing.T) {
	env := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	cfg, e := loadPauta(lookup)
	if e != nil || cfg.Mode != "" || cfg.Sales || cfg.Affiliates {
		t.Fatal("unsafe defaults")
	}
	for _, k := range []string{"SALES", "AFFILIATES", "MODE", "WEBHOOK_SECRET", "PORTAL_URL"} {
		env["ANPFUEL_PAUTA_"+k] = "true"
		if _, err := loadPauta(lookup); err == nil {
			t.Fatal(k)
		}
		delete(env, "ANPFUEL_PAUTA_"+k)
	}
	for _, k := range []string{"PRICE_ID", "LINK_ID", "LINK_URL", "PORTAL_URL", "WEBHOOK_SECRET"} {
		env["ANPFUEL_PAUTA_"+k] = "synthetic-payment-setting"
	}
	env["ANPFUEL_PAUTA_MODE"] = "test"
	cfg, e = loadPauta(lookup)
	if e != nil || cfg.Sales || cfg.Affiliates {
		t.Fatal("settings enabled a sale")
	}
	env["ANPFUEL_PAUTA_SALES"] = "true"
	cfg, e = loadPauta(lookup)
	if e != nil || !cfg.Sales || cfg.Affiliates {
		t.Fatal("independent switches")
	}
	env["ANPFUEL_PAUTA_AFFILIATES"] = "true"
	if _, err := loadPauta(lookup); err == nil {
		t.Fatal("missing cookie signing secret")
	}
	env["ANPFUEL_PAUTA_COOKIE_KEY"] = strings.Repeat("x", 32)
	cfg, e = loadPauta(lookup)
	if e != nil || !cfg.Affiliates {
		t.Fatal("explicit opt-in")
	}
	if strings.Contains((Config{Pauta: cfg}).LogValue().String(), "synthetic-payment-setting") {
		t.Fatal("settings leak")
	}
}
