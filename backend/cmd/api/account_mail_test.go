package main

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// The outbox in memory delivers to nobody, so only a development API starts
// with it. Without a mode there is no sender, and the code routes say so.
func TestAccountMailMemoryOnlyInDevelopment(t *testing.T) {
	for _, env := range []config.Environment{config.EnvStaging, config.EnvProduction, ""} {
		sender, err := newAccountMail(config.Config{Env: env, MailMode: "memory"})
		if err == nil || sender != nil {
			t.Errorf("%q accepts codes that reach nobody", env)
		} else if !strings.Contains(err.Error(), "ANPFUEL_MAIL_MODE") {
			t.Errorf("%q: the refusal does not name the variable: %v", env, err)
		}
	}
	if sender, err := newAccountMail(config.Config{Env: config.EnvDevelopment, MailMode: "memory"}); err != nil || sender == nil {
		t.Errorf("development outbox = %v, %v", sender, err)
	}
	for _, env := range []config.Environment{config.EnvDevelopment, config.EnvStaging, config.EnvProduction} {
		if sender, err := newAccountMail(config.Config{Env: env, MailMode: "off"}); err != nil || sender != nil {
			t.Errorf("%q off = %v, %v; want no sender", env, sender, err)
		}
	}
}
