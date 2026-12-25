package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// B-BR-BO-60: no key, no second factor; a malformed key stops the start
// without echoing the value.
func TestAdminSecondFactorKey(t *testing.T) {
	cfg, err := load(envFunc(nil))
	if err != nil || cfg.AdminTOTPKey != nil {
		t.Fatalf("the feature must be off by default: %v", err)
	}
	raw := bytes.Repeat([]byte{7}, 32)
	cfg, err = load(envFunc(map[string]string{keyAdminTOTPKey: " " + base64.StdEncoding.EncodeToString(raw) + "\n"}))
	if err != nil || !bytes.Equal(cfg.AdminTOTPKey, raw) {
		t.Fatalf("key not read: %v", err)
	}
	for _, bad := range []string{
		"not base64 at all!",
		base64.StdEncoding.EncodeToString(raw[:16]),
		base64.StdEncoding.EncodeToString(append(raw, 1)),
		strings.Repeat("a", 64),
	} {
		_, err := load(envFunc(map[string]string{keyAdminTOTPKey: bad}))
		if err == nil || !strings.Contains(err.Error(), keyAdminTOTPKey) || strings.Contains(err.Error(), bad) {
			t.Fatalf("%d characters: err=%v", len(bad), err)
		}
	}
}
