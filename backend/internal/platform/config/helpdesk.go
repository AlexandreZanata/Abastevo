package config

import (
	"fmt"
	"strconv"
)

const (
	keyHelpdeskEnabled       = "ANPFUEL_HELPDESK_ENABLED"
	keyHelpdeskStorageBudget = "ANPFUEL_HELPDESK_STORAGE_BUDGET_BYTES"
)

// loadHelpdesk reads the switch of the help reports, default off, and how many
// bytes their attachments may hold in all (B-BR-HELP-05). Zero keeps the
// module's default.
func loadHelpdesk(cfg *Config, getenv func(string) (string, bool)) error {
	if raw, present := getenv(keyHelpdeskEnabled); present {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("%s must be boolean", keyHelpdeskEnabled)
		}
		cfg.HelpdeskEnabled = enabled
	}
	raw, present := getenv(keyHelpdeskStorageBudget)
	if !present || raw == "" {
		return nil
	}
	budget, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || budget < 1 {
		return fmt.Errorf("%s must be a positive number of bytes", keyHelpdeskStorageBudget)
	}
	cfg.HelpdeskStorageBudgetBytes = budget
	return nil
}
