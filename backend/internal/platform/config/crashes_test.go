package config

import "testing"

func TestCrashSwitchDefaultsOff(t *testing.T) {
	for _, tc := range []struct {
		raw         string
		on, invalid bool
	}{{"", false, false}, {"false", false, false}, {"true", true, false}, {"invalid", false, true}} {
		env := map[string]string{}
		if tc.raw != "" {
			env["ANPFUEL_CRASH_REPORTS_ENABLED"] = tc.raw
		}
		cfg, err := load(envFunc(env))
		if (err != nil) != tc.invalid || cfg.CrashReportsEnabled != tc.on {
			t.Fatalf("switch %q: %v %v", tc.raw, cfg.CrashReportsEnabled, err)
		}
	}
}
