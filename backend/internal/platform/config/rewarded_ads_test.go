package config

import (
	"slices"
	"strings"
	"testing"
)

func TestRewardedAdsOffByDefaultWithRecommendedRule(t *testing.T) {
	cfg := loadRewardedAds(storeEnv(nil), EnvDevelopment)
	if cfg.Configured || cfg.AdUnit != "" || len(cfg.Issues) != 0 || cfg.RewardMinutes != 360 || cfg.DailyLimit != 4 || cfg.BankDays != 7 ||
		cfg.KeysURL != "https://www.gstatic.com/admob/reward/verifier-keys.json" {
		t.Fatalf("default %+v", cfg)
	}
}

func TestRewardedAdsCompleteAndInvalidConfiguration(t *testing.T) {
	cfg := loadRewardedAds(storeEnv(map[string]string{
		keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsRewardMinutes: "60", keyAdsDailyLimit: "24", keyAdsBankDays: "3",
		keyAdsKeysURL: "http://127.0.0.1:9000/keys.json",
	}), EnvDevelopment)
	if !cfg.Configured || cfg.RewardMinutes != 60 || cfg.DailyLimit != 24 || cfg.BankDays != 3 || cfg.KeysURL != "http://127.0.0.1:9000/keys.json" {
		t.Fatalf("complete %+v", cfg)
	}
	for name, env := range map[string]map[string]string{
		"app id instead of unit": {keyAdsRewardedUnit: "ca-app-pub-1234567890123456~1234567890"},
		"minutes zero":           {keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsRewardMinutes: "0"},
		"minutes text":           {keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsRewardMinutes: "six"},
		"daily too high":         {keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsDailyLimit: "49"},
		"bank too long":          {keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsBankDays: "32"},
		"plain http keys":        {keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsKeysURL: "http://keys.example/k.json"},
	} {
		if cfg := loadRewardedAds(storeEnv(env), EnvDevelopment); cfg.Configured || len(cfg.Issues) == 0 {
			t.Fatalf("%s: configured %+v", name, cfg)
		}
	}
}

func TestRewardedAdsOptionalIOSUnitDoesNotChangeAndroidActivation(t *testing.T) {
	const android = "ca-app-pub-1234567890123456/1234567890"
	const ios = "ca-app-pub-1234567890123456/1234567891"
	for _, test := range []struct{ primary, optional, want string }{
		{android, ios, ios}, {android, "", ""}, {android, android, ""}, {android, "bad", ""},
		{android, "ca-app-pub-2234567890123456/1234567891", ""}, {"", ios, ""},
	} {
		cfg := loadRewardedAds(storeEnv(map[string]string{keyAdsRewardedUnit: test.primary, keyAdsIOSRewardedUnit: test.optional}), EnvDevelopment)
		if cfg.Configured != (test.primary != "") || cfg.IOSAdUnit != test.want {
			t.Fatal("optional channel affected Android or activated the wrong iOS unit")
		}
		if (len(cfg.Issues) > 0) != (test.optional != "" && test.want == "") {
			t.Fatal("missing or unexpected optional channel diagnostic")
		}
	}
}

// B-BR-ADS-11: outside development the reward signatures are checked only with
// Google's own key list. Another address keeps the channel off, and the API
// still starts.
func TestRewardedAdsKeysComeFromGoogleOutsideDevelopment(t *testing.T) {
	const other = "https://keys.example.org/verifier-keys.json"
	for _, tc := range []struct {
		env, url   string
		configured bool
		used       string
	}{
		{"staging", "", true, defaultAdsKeysURL},
		{"staging", defaultAdsKeysURL, true, defaultAdsKeysURL},
		{"staging", other, false, defaultAdsKeysURL},
		{"staging", "http://127.0.0.1:9000/keys.json", false, defaultAdsKeysURL},
		{"production", defaultAdsKeysURL, true, defaultAdsKeysURL},
		{"production", other, false, defaultAdsKeysURL},
		{"development", other, true, other},
		{"development", "http://127.0.0.1:9000/keys.json", true, "http://127.0.0.1:9000/keys.json"},
	} {
		values := map[string]string{
			keyEnv: tc.env, keyDatabaseURL: "postgres://app:synthetic@db/app?sslmode=require", keyCanonicalHost: "fuel.example.org",
			keyCursorSecret: strings.Repeat("c", 32), keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsKeysURL: tc.url,
		}
		cfg, err := load(envFunc(values))
		if err != nil {
			t.Fatalf("%s %q: %v", tc.env, tc.url, err)
		}
		ads := cfg.RewardedAds
		if ads.Configured != tc.configured || ads.KeysURL != tc.used {
			t.Errorf("%s %q: configured=%v keys=%s", tc.env, tc.url, ads.Configured, ads.KeysURL)
		}
		if named := slices.ContainsFunc(ads.Issues, func(issue string) bool { return strings.HasPrefix(issue, keyAdsKeysURL) }); named == tc.configured || len(ads.Issues) > 1 {
			t.Errorf("%s %q: issues %q", tc.env, tc.url, ads.Issues)
		}
	}
}
