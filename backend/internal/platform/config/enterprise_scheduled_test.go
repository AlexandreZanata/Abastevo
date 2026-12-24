package config

import (
	"strings"
	"testing"
)

// B-BR-EMP-850: unattended company work is off unless somebody turns it on.
func TestEnterpriseScheduledWorkSwitch(t *testing.T) {
	cfg, err := load(envFunc(map[string]string{}))
	if err != nil || cfg.EnterpriseScheduledWorkEnabled {
		t.Fatal("default", err)
	}
	for _, raw := range []string{"true", "false"} {
		cfg, err := load(envFunc(map[string]string{keyEnterpriseScheduledWork: raw}))
		if err != nil || cfg.EnterpriseScheduledWorkEnabled != (raw == "true") {
			t.Fatal(raw, err)
		}
	}
	if _, err := load(envFunc(map[string]string{keyEnterpriseScheduledWork: "secret-value"})); err == nil ||
		!strings.Contains(err.Error(), keyEnterpriseScheduledWork) || strings.Contains(err.Error(), "secret-value") {
		t.Fatal("refusal", err)
	}
}
