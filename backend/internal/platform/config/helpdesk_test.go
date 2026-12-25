package config

import "testing"

func TestHelpReportsAreOffUnlessAsked(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "false": false, "true": true, "1": true} {
		cfg := Config{}
		err := loadHelpdesk(&cfg, func(key string) (string, bool) { return raw, key == keyHelpdeskEnabled && raw != "" })
		if err != nil || cfg.HelpdeskEnabled != want {
			t.Errorf("%q: %v %v", raw, cfg.HelpdeskEnabled, err)
		}
	}
	for _, env := range []map[string]string{
		{keyHelpdeskEnabled: "yes please"}, {keyHelpdeskEnabled: ""},
		{keyHelpdeskStorageBudget: "0"}, {keyHelpdeskStorageBudget: "-1"}, {keyHelpdeskStorageBudget: "5GiB"},
	} {
		if _, err := load(envFunc(env)); err == nil {
			t.Errorf("accepted %v", env)
		}
	}
}
