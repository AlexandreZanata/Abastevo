package config

import (
	"fmt"
	"strconv"
)

// priceHistorySwitch reads the switch of the two-year price history in the
// export (B-BR-HIST-17). It is on unless the setting says false.
func priceHistorySwitch(getenv func(string) (string, bool)) (bool, error) {
	raw, present := getenv("ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY")
	if !present {
		return true, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY must be boolean")
	}
	return enabled, nil
}
