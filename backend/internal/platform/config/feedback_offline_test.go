package config

import "testing"

func TestFeedbackOfflineDefaultsOff(t *testing.T) {
	cfg, err := load(envFunc(map[string]string{}))
	if err != nil || cfg.FeedbackOfflineEnabled {
		t.Fatal("offline enabled without a switch", err)
	}
	cfg, err = load(envFunc(map[string]string{keyFeedbackOfflineEnabled: "true"}))
	if err != nil || !cfg.FeedbackOfflineEnabled {
		t.Fatal("explicit opt-in lost", err)
	}
	if _, err := load(envFunc(map[string]string{keyFeedbackOfflineEnabled: "invalid"})); err == nil {
		t.Fatal("invalid opt-in")
	}
}
