package config

import (
	"fmt"
	"strconv"
)

// The server evaluates and dispatches price alerts only when asked
// (B-BR-PR37).
const keyAlertEvaluationEnabled = "ANPFUEL_ALERT_EVALUATION_ENABLED"

func loadAlertEvaluation(getenv func(string) (string, bool)) (bool, error) {
	raw, present := getenv(keyAlertEvaluationEnabled)
	if !present {
		return false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be boolean", keyAlertEvaluationEnabled)
	}
	return enabled, nil
}
