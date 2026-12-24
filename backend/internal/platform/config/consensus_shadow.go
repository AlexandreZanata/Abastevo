package config

import (
	"fmt"
	"strconv"
)

// The worker measures consensus-community-v3 beside the published v2 and
// logs counts only (docs/backend/community-pricing.md). Off by default.
const keyConsensusShadowEnabled = "ANPFUEL_CONSENSUS_SHADOW_ENABLED"

func loadConsensusShadow(getenv func(string) (string, bool)) (bool, error) {
	raw, present := getenv(keyConsensusShadowEnabled)
	if !present {
		return false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be boolean", keyConsensusShadowEnabled)
	}
	return enabled, nil
}
