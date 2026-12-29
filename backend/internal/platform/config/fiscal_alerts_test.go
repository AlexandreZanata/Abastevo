package config

import "testing"

func TestFiscalAlertsAreOffUnlessAsked(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "false": false, "true": true} {
		cfg, err := load(envFunc(map[string]string{keyEnv: string(EnvDevelopment), keyFiscalAlertsEnabled: raw}))
		if raw == "" {
			cfg, err = load(envFunc(map[string]string{keyEnv: string(EnvDevelopment)}))
		}
		if err != nil || cfg.FiscalAlertsEnabled != want {
			t.Errorf("%q: %v %v", raw, cfg.FiscalAlertsEnabled, err)
		}
	}
	if _, err := load(envFunc(map[string]string{keyFiscalAlertsEnabled: "yes please"})); err == nil {
		t.Error("took a word that is not a boolean")
	}
}
