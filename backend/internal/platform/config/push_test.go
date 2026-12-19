package config

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func pushEnv(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestLoadPushIsOffWithoutAKeyAndRecordsAnUnreadableOne(t *testing.T) {
	previous := readSecretFile
	t.Cleanup(func() { readSecretFile = previous })
	readSecretFile = func(path string) ([]byte, error) {
		switch path {
		case "/run/secrets/fcm.json":
			return []byte(`{"type":"service_account"}`), nil
		case "/run/secrets/empty.json":
			return nil, nil
		}
		return nil, errors.New("missing")
	}
	if cfg := loadPush(pushEnv(nil)); cfg.Configured() || len(cfg.Issues) != 0 {
		t.Errorf("unset: %+v", cfg)
	}
	for _, path := range []string{"/run/secrets/missing.json", "/run/secrets/empty.json"} {
		cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountFile: path}))
		if cfg.Configured() || len(cfg.Issues) != 1 || strings.Contains(cfg.Issues[0], "/run/secrets") {
			t.Errorf("%s: %+v", path, cfg)
		}
	}
	cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountFile: " /run/secrets/fcm.json "}))
	if !cfg.Configured() || len(cfg.Issues) != 0 {
		t.Fatalf("configured: %+v", cfg)
	}
	rendered := slog.AnyValue(Config{Push: cfg}).Resolve().String()
	if strings.Contains(rendered, "service_account") || !strings.Contains(rendered, "push_configured=true") {
		t.Errorf("log value = %s", rendered)
	}
}

func TestLoadPushAcceptsABase64KeyButNotBothSources(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte(`{"type":"service_account"}`))
	if cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountBase64: encoded})); !cfg.Configured() || len(cfg.Issues) != 0 {
		t.Errorf("base64: %+v", cfg)
	}
	for name, env := range map[string]map[string]string{
		"not base64": {keyFCMServiceAccountBase64: "%%%"},
		"both":       {keyFCMServiceAccountBase64: encoded, keyFCMServiceAccountFile: "/run/secrets/fcm.json"},
	} {
		if cfg := loadPush(pushEnv(env)); cfg.Configured() || len(cfg.Issues) != 1 || strings.Contains(cfg.Issues[0], encoded) {
			t.Errorf("%s: %+v", name, cfg)
		}
	}
}

func TestLoadPushRefusesOversizedOrEmptyKeys(t *testing.T) {
	previous := readSecretFile
	t.Cleanup(func() { readSecretFile = previous })
	readSecretFile = func(string) ([]byte, error) { return make([]byte, maxFCMKeyBytes+1), nil }
	if cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountFile: "/run/secrets/huge.json"})); cfg.Configured() || len(cfg.Issues) != 1 {
		t.Errorf("oversized file: %+v", cfg)
	}
	huge := base64.StdEncoding.EncodeToString(make([]byte, maxFCMKeyBytes+1))
	for name, value := range map[string]string{"oversized": huge, "decodes to nothing": "===="} {
		if cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountBase64: value})); cfg.Configured() || len(cfg.Issues) != 1 {
			t.Errorf("%s: %+v", name, cfg)
		}
	}
	if cfg := loadPush(pushEnv(map[string]string{keyFCMServiceAccountFile: "   ", keyFCMServiceAccountBase64: " "})); cfg.Configured() || len(cfg.Issues) != 0 {
		t.Errorf("blank values mean unset: %+v", cfg)
	}
}
