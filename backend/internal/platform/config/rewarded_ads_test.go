package config

import "testing"

func TestRewardedAdsOffByDefaultWithRecommendedRule(t *testing.T) {
	cfg := loadRewardedAds(storeEnv(nil))
	if cfg.Configured || cfg.AdUnit != "" || len(cfg.Issues) != 0 || cfg.RewardMinutes != 360 || cfg.DailyLimit != 4 || cfg.BankDays != 7 ||
		cfg.KeysURL != "https://www.gstatic.com/admob/reward/verifier-keys.json" {
		t.Fatalf("default %+v", cfg)
	}
}

func TestRewardedAdsCompleteAndInvalidConfiguration(t *testing.T) {
	cfg := loadRewardedAds(storeEnv(map[string]string{
		keyAdsRewardedUnit: "ca-app-pub-1234567890123456/1234567890", keyAdsRewardMinutes: "60", keyAdsDailyLimit: "24", keyAdsBankDays: "3",
		keyAdsKeysURL: "http://127.0.0.1:9000/keys.json",
	}))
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
		if cfg := loadRewardedAds(storeEnv(env)); cfg.Configured || len(cfg.Issues) == 0 {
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
		cfg := loadRewardedAds(storeEnv(map[string]string{keyAdsRewardedUnit: test.primary, keyAdsIOSRewardedUnit: test.optional}))
		if cfg.Configured != (test.primary != "") || cfg.IOSAdUnit != test.want {
			t.Fatal("optional channel affected Android or activated the wrong iOS unit")
		}
		if (len(cfg.Issues) > 0) != (test.optional != "" && test.want == "") {
			t.Fatal("missing or unexpected optional channel diagnostic")
		}
	}
}
