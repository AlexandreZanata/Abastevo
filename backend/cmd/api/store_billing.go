package main

import (
	"net/http"
	"time"

	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters/admob"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters/googlepush"
	subscriptionapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// storeChannels maps validated configuration to the store channels. A
// channel with configuration issues stays nil, so it stays off.
func storeChannels(cfg config.StoreBillingConfig) subscriptionadapters.StoreChannels {
	channels := subscriptionadapters.StoreChannels{
		Environment: cfg.Environment, TokenKey: cfg.TokenKey, BindingKey: cfg.BindingKey,
		HTTP: &http.Client{Timeout: 5 * time.Second},
	}
	if cfg.Play.Configured {
		channels.Play = &subscriptionadapters.PlayChannel{
			PackageName: cfg.Play.PackageName, ServiceAccountJSON: cfg.Play.ServiceAccountJSON, Products: cfg.Play.Products,
			TestAccounts: cfg.Play.TestAccounts,
		}
	}
	if cfg.AppStore.Configured {
		channels.AppStore = &subscriptionadapters.AppStoreChannel{
			BundleID: cfg.AppStore.BundleID, IssuerID: cfg.AppStore.IssuerID, KeyID: cfg.AppStore.KeyID,
			PrivateKeyPEM: cfg.AppStore.PrivateKeyPEM, Products: cfg.AppStore.Products,
			SandboxFallback: cfg.AppStore.SandboxFallback, TestAccounts: cfg.AppStore.TestAccounts,
		}
	}
	return channels
}

// playPushVerifier authenticates Pub/Sub push for RTDN, or is nil while the
// push identity is not configured (the route then answers 503).
func playPushVerifier(cfg config.StoreBillingConfig) *googlepush.Verifier {
	if !cfg.Play.Configured || !cfg.Play.PushConfigured {
		return nil
	}
	keys := &googlepush.HTTPKeys{Client: &http.Client{Timeout: 5 * time.Second}}
	return &googlepush.Verifier{Audience: cfg.Play.PushAudience, ServiceAccount: cfg.Play.PushServiceAccount, Keys: keys.Key}
}

// rewardedAds composes the rewarded-ad channel (B-BR-ADS-01..11). An
// unconfigured channel keeps the offer readable ("off") and answers 503 to
// tickets and callbacks.
func rewardedAds(cfg config.RewardedAdsConfig, store *subscriptionadapters.Store) *subscriptionapp.AdRewards {
	ads := &subscriptionapp.AdRewards{
		Store: store, Clock: time.Now,
		Policy: subscriptiondomain.AdRewardPolicy{RewardMinutes: cfg.RewardMinutes, DailyLimit: cfg.DailyLimit, BankDays: cfg.BankDays},
		NewID: func() string {
			id, err := newUUID()
			if err != nil {
				return ""
			}
			return id
		},
	}
	if cfg.Configured {
		ads.AdUnit = cfg.AdUnit
		ads.IOSAdUnit = cfg.IOSAdUnit
		ads.Verifier = admob.Verifier{Keys: &admob.HTTPKeys{URL: cfg.KeysURL, Client: &http.Client{Timeout: 5 * time.Second}}}
	}
	return ads
}
