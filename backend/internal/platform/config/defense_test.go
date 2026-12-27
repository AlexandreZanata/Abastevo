package config

import (
	"strings"
	"testing"
)

func TestDefenseIsOffUnlessAsked(t *testing.T) {
	d := loadDefense(pushEnv(map[string]string{}))
	if d.Mode != "off" || d.Problem != "" || len(d.Exempt) != 0 {
		t.Fatalf("%+v", d)
	}
	d = loadDefense(pushEnv(map[string]string{keyDefenseMode: " act ", keyDefenseExempt: "192.0.2.0/24, 198.51.100.7\n2001:db8::/32\n", keyDefensePolicy: "{}"}))
	if d.Mode != "act" || d.Problem != "" || len(d.Exempt) != 3 || d.Policy != "{}" {
		t.Fatalf("%+v", d)
	}
}

// B-BR-DEF-10: a typing mistake turns the defence off and says so. The API and
// the worker start without it.
func TestAnUnknownDefenseModeIsOffAndTold(t *testing.T) {
	for _, wrong := range []string{"on", "Act", "observar", "act observe"} {
		if d := loadDefense(pushEnv(map[string]string{keyDefenseMode: wrong})); d.Mode != "off" || !strings.Contains(d.Problem, keyDefenseMode) || strings.Contains(d.Problem, wrong+" ") {
			t.Errorf("%q: %+v", wrong, d)
		}
	}
}
