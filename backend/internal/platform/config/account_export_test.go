package config

import "testing"

func TestAccountExportIsOffUnlessAsked(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "true": true, "false": false} {
		var cfg Config
		err := loadAccountExport(&cfg, func(string) (string, bool) { return raw, raw != "" })
		if err != nil || cfg.AccountExportEnabled != want {
			t.Errorf("%q: %v %v", raw, cfg.AccountExportEnabled, err)
		}
	}
	var cfg Config
	if loadAccountExport(&cfg, func(string) (string, bool) { return "yes please", true }) == nil {
		t.Error("an unreadable switch must stop the process")
	}
}
