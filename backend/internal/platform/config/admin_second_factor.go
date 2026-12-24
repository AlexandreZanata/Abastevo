package config

import (
	"encoding/base64"
	"fmt"
	"strings"
)

const keyAdminTOTPKey = "ANPFUEL_ADMIN_TOTP_KEY"

// loadAdminTOTPKey reads the sealing key of the backoffice second factor
// (B-BR-BO-40). Unset keeps the feature off.
func loadAdminTOTPKey(getenv func(string) (string, bool)) ([]byte, error) {
	raw := strings.TrimSpace(getenvValue(getenv, keyAdminTOTPKey))
	if raw == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%s must be 32 bytes in base64", keyAdminTOTPKey)
	}
	return key, nil
}
