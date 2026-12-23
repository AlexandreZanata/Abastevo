package config

import "testing"

// B-BR-COIN-19: the program is off until the switch is exactly on, a value
// that is not a boolean stops the start, and the log shows only the switch.
func TestCoinsSwitch(t *testing.T) {
	cfg, err := load(envFunc(nil))
	if err != nil || cfg.CoinsEnabled {
		t.Fatalf("default %v %v", cfg.CoinsEnabled, err)
	}
	for raw, want := range map[string]bool{"true": true, "false": false} {
		cfg, err := load(envFunc(map[string]string{keyCoinsEnabled: raw}))
		if err != nil || cfg.CoinsEnabled != want {
			t.Fatalf("%s: %v %v", raw, cfg.CoinsEnabled, err)
		}
		logged := false
		for _, attribute := range cfg.LogValue().Group() {
			if attribute.Key == "coins_enabled" {
				logged = attribute.Value.Bool() == want
			}
		}
		if !logged {
			t.Fatalf("%s: the switch is not in the start log", raw)
		}
	}
	for _, raw := range []string{"", "on", "enabled"} {
		if _, err := load(envFunc(map[string]string{keyCoinsEnabled: raw})); err == nil {
			t.Fatalf("%q was accepted", raw)
		}
	}
}
