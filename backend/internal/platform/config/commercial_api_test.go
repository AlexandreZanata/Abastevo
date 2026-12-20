package config

import (
	"strings"
	"testing"
)

func TestLoadCommercialAPIValidation(t *testing.T) {
	base := func(extra map[string]string) func(string) (string, bool) {
		m := map[string]string{"ANPFUEL_ENV": "development"}
		for k, v := range extra {
			m[k] = v
		}
		return func(k string) (string, bool) {
			v, ok := m[k]
			return v, ok
		}
	}
	if _, err := loadCommercialAPI(base(nil), EnvDevelopment); err != nil {
		t.Fatalf("disabled default must pass: %v", err)
	}
	if _, err := loadCommercialAPI(base(map[string]string{"ANPFUEL_DATA_API_ENABLED": "true"}), EnvDevelopment); err == nil {
		t.Fatal("enabled without dedicated verifier secret must fail closed (EMP-DATA-002)")
	}
	secret := strings.Repeat("k", 32)
	cfg, err := loadCommercialAPI(base(map[string]string{
		"ANPFUEL_DATA_API_ENABLED":             "true",
		"ANPFUEL_DATA_KEY_VERIFIER_SECRET":     secret,
		"ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED": "true",
	}), EnvDevelopment)
	if err != nil || !cfg.Enabled || !cfg.FreeSignupEnabled {
		t.Fatalf("valid config failed: cfg=%+v err=%v", cfg, err)
	}
	if _, err := loadCommercialAPI(base(map[string]string{
		"ANPFUEL_DATA_API_ENABLED":                "true",
		"ANPFUEL_DATA_KEY_VERIFIER_SECRET":        secret,
		"ANPFUEL_DATA_API_AUTH_CACHE_TTL_SECONDS": "120",
	}), EnvDevelopment); err == nil {
		t.Fatal("auth cache ttl above 30s must be refused")
	}
	if _, err := loadCommercialAPI(base(map[string]string{
		"ANPFUEL_DATA_API_ENABLED":         "true",
		"ANPFUEL_DATA_KEY_VERIFIER_SECRET": secret,
		"ANPFUEL_DATA_API_BILLING_MODE":    "test",
	}), EnvDevelopment); err == nil {
		t.Fatal("incomplete billing config must fail closed")
	}
}
