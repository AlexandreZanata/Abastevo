package main

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// B-BR-BO-60: only the sealing key turns the second factor on.
func TestAdminSecondFactorNeedsItsKey(t *testing.T) {
	for _, tc := range []struct {
		key []byte
		on  bool
	}{{nil, false}, {make([]byte, 32), true}} {
		handler, ok := newAdminHandler(config.Config{Env: config.EnvDevelopment, AdminKeyHashes: []string{strings.Repeat("ab", 32)}, AdminTOTPKey: tc.key}, nil, nil)
		if !ok {
			t.Fatal("admin surface not composed")
		}
		store := handler.Service.Store.(*adapters.Store)
		if (handler.Service.Factors != nil) != tc.on || (store.Sealer != nil) != tc.on {
			t.Errorf("key %d bytes: on=%v", len(tc.key), !tc.on)
		}
	}
}

// A standby can be some minutes old, so the state of a factor is never read
// from one (B-BR-BO-61).
func TestSecondFactorStaysOnThePrimary(t *testing.T) {
	list := loadSplitReads(t)
	for _, path := range []string{"/v1/admin/session", "/v1/admin/second-factor"} {
		if list.splits(path) {
			t.Errorf("%s could be answered by a standby", path)
		}
	}
}
