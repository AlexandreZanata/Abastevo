package main

import (
	"maps"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// B-BR-STORE-16: the API and the worker follow the same App Store review list.
// Without it a refresh would end the purchase that the API accepted.
func TestStoreChannelsKeepTheAppStoreReviewList(t *testing.T) {
	list := map[string]struct{}{"77777777-7777-4777-8777-777777777777": {}}
	channels := storeChannels(config.StoreBillingConfig{Environment: "production",
		AppStore: config.AppStoreConfig{Configured: true, SandboxFallback: true, TestAccounts: list}})
	if channels.AppStore == nil || !channels.AppStore.SandboxFallback || !maps.Equal(channels.AppStore.TestAccounts, list) {
		t.Fatalf("app store channel %+v", channels.AppStore)
	}
}
