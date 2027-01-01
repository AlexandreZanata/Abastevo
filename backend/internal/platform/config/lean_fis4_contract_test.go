package config

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Replays contracts/lean Fis4Operations.lean. An empty value stands for an absent one: the switch reads both alike.
func TestLeanFis4FiscalSwitch(t *testing.T) {
	type in struct {
		Raw, Named, Env string
		Enterprise      bool
	}
	leancontract.Replay(t, "fis4/fiscal-switch", func(c in) string {
		env := map[string]string{}
		if c.Raw != "" {
			env[keyFiscalEnabled] = c.Raw
		}
		if c.Named != "" {
			env[keyEnv] = c.Named
		}
		open, err := loadFiscalEnabled(envFunc(env), Config{Env: Environment(c.Env), EnterpriseEnabled: c.Enterprise})
		switch {
		case err != nil && !open:
			return "refused"
		case open:
			return "open"
		}
		return "closed"
	})
}
