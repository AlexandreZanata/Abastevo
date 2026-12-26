package config

import "testing"

func TestSourceChecksAndTheirAlertsAreOffUnlessAsked(t *testing.T) {
	for _, tc := range []struct {
		env            map[string]string
		checks, alerts bool
	}{
		{map[string]string{}, false, false},
		{map[string]string{keySourceHealthEnabled: "true"}, true, false},
		{map[string]string{keySourceAlertsEnabled: "true"}, false, true},
		{map[string]string{keySourceHealthEnabled: "1", keySourceAlertsEnabled: "false"}, true, false},
	} {
		cfg, err := load(envFunc(tc.env))
		if err != nil || cfg.SourceHealthEnabled != tc.checks || cfg.SourceAlertsEnabled != tc.alerts {
			t.Errorf("%v: checks %v, alerts %v, %v", tc.env, cfg.SourceHealthEnabled, cfg.SourceAlertsEnabled, err)
		}
	}
	for _, key := range []string{keySourceHealthEnabled, keySourceAlertsEnabled} {
		if _, err := load(envFunc(map[string]string{key: "yes please"})); err == nil {
			t.Errorf("%s took a word that is not a boolean", key)
		}
	}
}
