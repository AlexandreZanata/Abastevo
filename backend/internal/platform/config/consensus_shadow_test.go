package config

import "testing"

func TestConsensusShadowSwitchIsOffByDefault(t *testing.T) {
	for _, tc := range []struct {
		value   string
		present bool
		want    bool
		fails   bool
	}{
		{present: false},
		{value: "false", present: true},
		{value: "true", present: true, want: true},
		{value: "", present: true, fails: true},
		{value: "yes please", present: true, fails: true},
	} {
		got, err := loadConsensusShadow(func(key string) (string, bool) {
			if key != "ANPFUEL_CONSENSUS_SHADOW_ENABLED" {
				t.Fatalf("read %q", key)
			}
			return tc.value, tc.present
		})
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%q (present %v) = %v %v", tc.value, tc.present, got, err)
		}
	}
}
