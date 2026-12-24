package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// findingWorkerHandlers composes the detection of operational findings
// (B-BR-EMP-661) and the escalation of the overdue ones (B-BR-EMP-851) with the
// enterprise switch; both need only the ordinary runtime pool and run on the
// general dispatcher.
func findingWorkerHandlers(enabled, billing bool, pool *pgxpool.Pool) ([]jobs.Handler, error) {
	o := enterprisesuite.Options{Enabled: enabled, BillingEnabled: billing, Pool: pool}
	detection, err := enterprisesuite.FindingHandlers(o)
	if err != nil {
		return nil, err
	}
	escalation, err := enterprisesuite.FindingEscalationHandlers(o)
	if err != nil {
		return nil, err
	}
	// Report schedules run on the general dispatcher too (B-BR-EMP-859).
	reports, err := enterprisesuite.ReportScheduleHandlers(o)
	if err != nil {
		return nil, err
	}
	return append(append(detection, escalation...), reports...), nil
}

// findingEscalationSchedule looks once a day for findings that nobody took.
func findingEscalationSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "org-finding-escalation-daily", Kind: intelpg.FindingEscalationKind, Version: 1,
		Interval: 24 * time.Hour, Enabled: enabled, Reason: "unattended company work disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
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
