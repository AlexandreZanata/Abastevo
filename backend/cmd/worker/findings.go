package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// findingWorkerHandlers composes the detection of operational findings
// (B-BR-EMP-661) with the enterprise switch; it needs only the ordinary
// runtime pool and runs on the general dispatcher.
func findingWorkerHandlers(enabled bool, pool *pgxpool.Pool) ([]jobs.Handler, error) {
	return enterprisesuite.FindingHandlers(enterprisesuite.Options{Enabled: enabled, Pool: pool})
}

// findingDetectionSchedule looks every hour for companies whose fuelings or
// readings changed.
func findingDetectionSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "org-finding-detection-hourly", Kind: intelpg.FindingDetectionKind, Version: 1,
		Interval: time.Hour, Enabled: enabled, Reason: "enterprise disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}
