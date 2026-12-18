package config

import (
	"encoding/base64"
	"strings"
)

// Push delivery (ADR-029, B-BR-NOTIF-07): the FCM service account key comes
// from a mounted file or, for deployments whose secrets arrive as
// environment variables, a base64 value. Without it nothing is sent and
// startup still succeeds; an unusable value records an issue instead.
const (
	keyFCMServiceAccountFile   = "ANPFUEL_FCM_SERVICE_ACCOUNT_FILE"
	keyFCMServiceAccountBase64 = "ANPFUEL_FCM_SERVICE_ACCOUNT_BASE64"
	maxFCMKeyBytes             = 16 << 10
)

// PushConfig holds the push sender key. It is excluded from LogValue.
type PushConfig struct {
	FCMServiceAccountJSON []byte
	Issues                []string
}

// Configured reports a loaded FCM key.
func (p PushConfig) Configured() bool { return len(p.FCMServiceAccountJSON) > 0 }

func loadPush(getenv func(string) (string, bool)) PushConfig {
	var cfg PushConfig
	text := func(key string) string {
		raw, _ := getenv(key)
		return strings.TrimSpace(raw)
	}
	path, encoded := text(keyFCMServiceAccountFile), text(keyFCMServiceAccountBase64)
	switch {
	case path != "" && encoded != "":
		cfg.Issues = append(cfg.Issues, "set only one of "+keyFCMServiceAccountFile+" and "+keyFCMServiceAccountBase64)
	case path != "":
		key, err := readSecretFile(path)
		if err != nil || len(key) == 0 || len(key) > maxFCMKeyBytes {
			cfg.Issues = append(cfg.Issues, keyFCMServiceAccountFile+" must name a readable service account JSON key")
			return cfg
		}
		cfg.FCMServiceAccountJSON = key
	case encoded != "":
		key, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(key) == 0 || len(key) > maxFCMKeyBytes {
			cfg.Issues = append(cfg.Issues, keyFCMServiceAccountBase64+" must be a base64 service account JSON key")
			return cfg
		}
		cfg.FCMServiceAccountJSON = key
	}
	return cfg
}
