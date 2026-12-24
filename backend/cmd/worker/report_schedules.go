package main

import (
	"time"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// reportSchedule looks every 15 minutes for report schedules that are due and
// for scheduled files that became ready (B-BR-EMP-859, 860). It starts only
// with the unattended-work switch and private storage.
func reportSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "org-report-schedule", Kind: intelpg.ReportScheduleKind, Version: 1,
		Interval: 15 * time.Minute, Enabled: enabled, Reason: "unattended company work or private storage disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} }, Coalesce: true,
	}
}
