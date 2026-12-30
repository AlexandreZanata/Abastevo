package config

import (
	"strings"
	"testing"
)

func TestMarketProCredentialsAreIsolatedAndRedacted(t *testing.T) {
	const prefix = "ANPFUEL_MARKET_PRO_"
	env := map[string]string{}
	get := func(key string) (string, bool) { v, ok := env[strings.TrimPrefix(key, prefix)]; return v, ok }
	c, err := loadMarketPro(get)
	if err != nil || c.Mode != "" || c.Sales {
		t.Fatal("not disabled by default")
	}
	key := "rk_" + "test_" + strings.Repeat("x", 20)
	env = map[string]string{"MODE": "test", "PRICE_ID": "price_synthetic", "PORTAL_CONFIG_ID": "bpc_synthetic", "SECRET_KEY": key, "WEBHOOK_SECRET": "whsec_" + strings.Repeat("y", 22)}
	c, err = loadMarketPro(get)
	if err != nil || c.Sales {
		t.Fatal("sales accidentally enabled")
	}
	env["SALES"] = "true"
	c, err = loadMarketPro(get)
	if err != nil || !c.Sales {
		t.Fatal("explicit sales")
	}
	log := (Config{MarketPro: c}).LogValue().String()
	for _, field := range []string{"WEBHOOK_SECRET", "SECRET_KEY", "PRICE_ID", "PORTAL_CONFIG_ID", "MODE"} {
		v := env[field]
		if field != "MODE" && strings.Contains(log, v) {
			t.Fatal("secret in log")
		}
		delete(env, field)
		if _, err := loadMarketPro(get); err == nil {
			t.Error(field)
		}
		env[field] = v
	}
	for field, value := range map[string]string{"MODE": "live", "SALES": "yes", "PRICE_ID": "price_m?x=1", "SECRET_KEY": "sk_" + strings.TrimPrefix(key, "rk_"), "WEBHOOK_SECRET": "test"} {
		v := env[field]
		env[field] = value
		if _, err := loadMarketPro(get); err == nil || strings.Contains(err.Error(), key) {
			t.Error(field)
		}
		env[field] = v
	}
}
