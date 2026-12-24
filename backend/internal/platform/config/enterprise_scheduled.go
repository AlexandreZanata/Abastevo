package config

import (
	"fmt"
	"strconv"
)

// keyEnterpriseScheduledWork starts the unattended company work: the
// escalation of overdue findings and the run of report schedules (B-BR-EMP-850).
const keyEnterpriseScheduledWork = "ANPFUEL_ENTERPRISE_SCHEDULED_WORK_ENABLED"

func loadEnterpriseScheduledWork(getenv func(string) (string, bool)) (bool, error) {
	raw, present := getenv(keyEnterpriseScheduledWork)
	if !present {
		return false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be boolean", keyEnterpriseScheduledWork)
	}
	return enabled, nil
}
