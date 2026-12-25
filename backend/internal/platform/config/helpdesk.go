package config

import (
	"fmt"
	"strconv"
)

const keyHelpdeskStorageBudget = "ANPFUEL_HELPDESK_STORAGE_BUDGET_BYTES"

// loadHelpdesk reads how many bytes the attachments of help reports may hold
// in all (B-BR-HELP-05). Zero keeps the module's default.
func loadHelpdesk(cfg *Config, getenv func(string) (string, bool)) error {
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
