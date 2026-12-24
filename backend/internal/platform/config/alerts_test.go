package config

import "testing"

func TestAlertEvaluationIsOffUnlessAsked(t *testing.T) {
	for raw, want := range map[string]struct{ on, invalid bool }{
		"": {}, "false": {}, "true": {on: true}, "yes": {invalid: true},
	} {
		env := map[string]string{}
		if raw != "" {
			env[keyAlertEvaluationEnabled] = raw
		}
		on, err := loadAlertEvaluation(pushEnv(env))
		if on != want.on || (err != nil) != want.invalid {
			t.Errorf("%q: %v %v", raw, on, err)
		}
	}
}
