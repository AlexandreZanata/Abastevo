package config

import "testing"

func TestPriceHistoryIsOnUnlessSwitchedOff(t *testing.T) {
	for value, want := range map[string]bool{"": true, "true": true, "false": false} {
		cfg, err := load(func(key string) (string, bool) {
			if key != "ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY" || value == "" {
				return "", false
			}
			return value, true
		})
		if err != nil || cfg.EnterprisePriceHistory != want {
			t.Errorf("%q: %t, %v", value, cfg.EnterprisePriceHistory, err)
		}
	}
	if _, err := load(func(key string) (string, bool) {
		if key != "ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY" {
			return "", false
		}
		return "no", true
	}); err == nil {
		t.Error("invalid switch accepted")
	}
}
