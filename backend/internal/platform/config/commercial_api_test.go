package config

import (
	"maps"
	"slices"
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

// BR-API-004: a secret that serves two purposes is reported by the names of its
// variables. The process still starts with every channel as configured.
func TestReusedSecretsAreNamedNeverShown(t *testing.T) {
	withSecretFiles(t, map[string]string{"/run/secrets/play.json": `{"type":"service_account"}`, "/run/secrets/appstore.p8": "synthetic-p8-key"})
	cursor, own := strings.Repeat("c", 40), strings.Repeat("v", 40)
	base := completeStoreEnv()
	maps.Copy(base, map[string]string{
		keyEnv: "production", keyDatabaseURL: "postgres://app:synthetic@db/app?sslmode=require", keyCanonicalHost: "fuel.example.org",
		keyCursorSecret: cursor, keyDataVerifier: own, keyDataVerifierNext: strings.Repeat("n", 40),
	})
	for _, tc := range []struct {
		name string
		with map[string]string
		want []string
	}{
		{"separate secrets", nil, nil},
		{"verifier", map[string]string{keyDataVerifier: cursor}, []string{keyDataVerifier + " repeats " + keyCursorSecret}},
		{"a line end does not separate them", map[string]string{keyDataVerifier: cursor + "\n", keyCursorSecret: cursor + "\n"}, []string{keyDataVerifier + " repeats " + keyCursorSecret}},
		{"next verifier", map[string]string{keyDataVerifierNext: cursor}, []string{keyDataVerifierNext + " repeats " + keyCursorSecret}},
		{"store keys", map[string]string{keyStoreBindingKey: base[keyStoreTokenKey]}, []string{keyStoreBindingKey + " repeats " + keyStoreTokenKey}},
		{"no secrets of the optional products", map[string]string{keyDataVerifier: "", keyDataVerifierNext: "", keyPlayProducts: "", keyPlayServiceAccountFile: "",
			keyAppStoreProducts: "", keyAppStoreIssuerID: "", keyAppStoreKeyID: "", keyAppStorePrivateKeyFile: ""}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := maps.Clone(base)
			maps.Copy(values, tc.with)
			cfg, err := load(envFunc(values))
			if err != nil {
				t.Fatal(err)
			}
			if values[keyPlayProducts] != "" && (!cfg.StoreBilling.Play.Configured || !cfg.StoreBilling.AppStore.Configured) {
				t.Fatal("a repeated secret turned a store channel off")
			}
			got := cfg.ReusedSecrets()
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q; want %q", got, tc.want)
			}
			for _, secret := range []string{cursor, own, base[keyStoreTokenKey], base[keyStoreBindingKey]} {
				if strings.Contains(strings.Join(got, "\n"), secret) {
					t.Fatal("a secret value is in the report")
				}
			}
		})
	}
}
