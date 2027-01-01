package config

import (
	"strings"
	"testing"
)

// B-BR-BO-37: requests to represent a station start the collection of personal
// documents, so the switch is off by default and refuses to open without the
// private storage that keeps them.
func TestStationClaimsSwitchNeedsPrivateStorage(t *testing.T) {
	storage := r2Vars(map[string]string{
		keyR2Endpoint: "https://xxx.r2.cloudflarestorage.com",
		keyR2Bucket:   "synthetic-bucket",
		keyR2Access:   "synthetic-id",
		keyR2Secret:   "synthetic-value-32-bytes-long-placeholder",
	})
	with := func(switched string) map[string]string {
		vars := map[string]string{keyStationClaimsEnabled: switched}
		for name, value := range storage {
			vars[name] = value
		}
		return vars
	}
	for _, tc := range []struct {
		name string
		vars map[string]string
		on   bool
		fail bool
	}{
		{"nothing set", nil, false, false},
		{"storage alone", storage, false, false},
		{"on with storage", with("true"), true, false},
		{"off with storage", with("false"), false, false},
		{"on without storage", map[string]string{keyStationClaimsEnabled: "true"}, false, true},
		{"not a boolean", with("yes please"), false, true},
	} {
		cfg, err := load(envFunc(tc.vars))
		if (err != nil) != tc.fail || cfg.StationClaimsEnabled != tc.on {
			t.Errorf("%s: on=%v err=%v", tc.name, cfg.StationClaimsEnabled, err)
		}
		if err != nil && !strings.Contains(err.Error(), keyStationClaimsEnabled) {
			t.Errorf("%s: the error names no variable: %v", tc.name, err)
		}
	}
}
