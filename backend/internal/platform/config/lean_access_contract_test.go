package config

import (
	"strings"
	"testing"
)

// BR-API-004: a verifier secret needs 32 bytes, now and for the rotation, also
// while the API is off. One comparison needs no model, so there is no Lean file.
func TestAccessVerifierSecretsNeed32Bytes(t *testing.T) {
	good := strings.Repeat("k", 32)
	for _, enabled := range []string{"true", "false"} {
		for _, c := range []struct {
			secret, next string
			accepted     bool
		}{
			{good, "", true}, {good, good, true}, {good[1:], "", false}, {good, good[1:], false},
			{good[1:] + "\n", "", false}, {good, " " + good[1:], false},
		} {
			values := map[string]string{"ANPFUEL_DATA_API_ENABLED": enabled, keyDataVerifier: c.secret, keyDataVerifierNext: c.next}
			_, err := loadCommercialAPI(func(name string) (string, bool) {
				value, ok := values[name]
				return value, ok
			}, EnvDevelopment)
			if (err == nil) != c.accepted {
				t.Errorf("enabled %s, %d and %d bytes: %v", enabled, len(c.secret), len(c.next), err)
			}
			if err != nil && strings.Contains(err.Error(), good[1:]) {
				t.Error("the message shows the secret")
			}
		}
	}
}
