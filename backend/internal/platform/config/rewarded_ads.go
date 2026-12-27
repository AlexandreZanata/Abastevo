package config

import (
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Rewarded ads (docs/product/payments/rewarded-ads.md, B-BR-ADS-11): the
// channel stays off until the rewarded ad unit is set. A value out of bounds
// records an issue and keeps the channel off instead of failing startup.
const (
	keyAdsIOSRewardedUnit = "ANPFUEL_ADS_IOS_REWARDED_AD_UNIT"
	keyAdsRewardedUnit    = "ANPFUEL_ADS_REWARDED_AD_UNIT"
	keyAdsRewardMinutes   = "ANPFUEL_ADS_REWARD_MINUTES"
	keyAdsDailyLimit      = "ANPFUEL_ADS_DAILY_LIMIT"
	keyAdsBankDays        = "ANPFUEL_ADS_BANK_DAYS"
	keyAdsKeysURL         = "ANPFUEL_ADS_SSV_KEYS_URL"
	defaultAdsKeysURL     = "https://www.gstatic.com/admob/reward/verifier-keys.json"
)

var adUnitPattern = regexp.MustCompile(`^ca-app-pub-[0-9]{16}/[0-9]{10}$`)

// RewardedAdsConfig holds the AdMob rewarded ad unit (a public ID) and the
// reward rule. Nothing here is secret: SSV signatures use Google's keys.
type RewardedAdsConfig struct {
	AdUnit        string
	IOSAdUnit     string
	RewardMinutes int
	DailyLimit    int
	BankDays      int
	KeysURL       string
	Configured    bool
	Issues        []string
}

func loadRewardedAds(getenv func(string) (string, bool), env Environment) RewardedAdsConfig {
	cfg := RewardedAdsConfig{RewardMinutes: 360, DailyLimit: 4, BankDays: 7, KeysURL: defaultAdsKeysURL}
	text := func(key string) string {
		raw, _ := getenv(key)
		return strings.TrimSpace(raw)
	}
	number := func(key string, dst *int, low, high int) {
		raw := text(key)
		if raw == "" {
			return
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < low || n > high {
			cfg.Issues = append(cfg.Issues, key+" out of range")
			return
		}
		*dst = n
	}
	number(keyAdsRewardMinutes, &cfg.RewardMinutes, 1, 1440)
	number(keyAdsDailyLimit, &cfg.DailyLimit, 1, 48)
	number(keyAdsBankDays, &cfg.BankDays, 1, 31)
	if cfg.RewardMinutes > cfg.BankDays*24*60 {
		cfg.Issues = append(cfg.Issues, keyAdsRewardMinutes+" exceeds "+keyAdsBankDays)
	}
	if raw := text(keyAdsKeysURL); raw != "" {
		switch {
		case env != EnvDevelopment && raw != defaultAdsKeysURL:
			// These keys decide which rewards are real.
			cfg.Issues = append(cfg.Issues, keyAdsKeysURL+" can change only in development")
		case !keysURLAllowed(raw):
			cfg.Issues = append(cfg.Issues, keyAdsKeysURL+" must be https or loopback http")
		default:
			cfg.KeysURL = raw
		}
	}
	cfg.AdUnit = text(keyAdsRewardedUnit)
	if cfg.AdUnit != "" && !adUnitPattern.MatchString(cfg.AdUnit) {
		cfg.Issues = append(cfg.Issues, keyAdsRewardedUnit+" is not an AdMob ad unit ID")
	}
	cfg.Configured = cfg.AdUnit != "" && len(cfg.Issues) == 0
	// An unusable extra unit must not stop valid callbacks from Android.
	if unit := text(keyAdsIOSRewardedUnit); unit != "" {
		publisher, _, _ := strings.Cut(cfg.AdUnit, "/")
		if cfg.Configured && adUnitPattern.MatchString(unit) && strings.HasPrefix(unit, publisher+"/") && unit != cfg.AdUnit {
			cfg.IOSAdUnit = unit
		} else {
			cfg.Issues = append(cfg.Issues, keyAdsIOSRewardedUnit+" needs a distinct unit from the configured publisher")
		}
	}
	return cfg
}

// keysURLAllowed accepts https, or http on a loopback host for local tests.
func keysURLAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))
}

func (c RewardedAdsConfig) logValue() slog.Value {
	return slog.GroupValue(
		slog.Bool("configured", c.Configured),
		slog.Bool("ios_configured", c.IOSAdUnit != ""),
		slog.Int("reward_minutes", c.RewardMinutes),
		slog.Int("daily_limit", c.DailyLimit),
		slog.Int("bank_days", c.BankDays),
		slog.Int("issues", len(c.Issues)),
	)
}
