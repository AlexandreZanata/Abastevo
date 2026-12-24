package config

import (
	"fmt"
	"strconv"
)

const keyAccountExportEnabled = "ANPFUEL_ACCOUNT_EXPORT_ENABLED"

// loadAccountExport reads the switch of the account data export, default off.
func loadAccountExport(cfg *Config, getenv func(string) (string, bool)) error {
	raw, present := getenv(keyAccountExportEnabled)
	if !present {
		return nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return fmt.Errorf("%s must be boolean", keyAccountExportEnabled)
	}
	cfg.AccountExportEnabled = enabled
	return nil
}
