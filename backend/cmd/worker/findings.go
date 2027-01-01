package main

import (
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// findingWorkerHandlers composes the detection of operational findings
// (B-BR-EMP-661), the escalation of the overdue ones (B-BR-EMP-851) and the
// evaluation of the preventive services (UC-MAINT-02) with the enterprise
// switch; all need only the ordinary runtime pool and run on the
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
	services, err := enterprisesuite.MaintenanceHandlers(o)
	if err != nil {
		return nil, err
	}
	return slices.Concat(detection, escalation, reports, services), nil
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

// serviceEvaluationSchedule compares the preventive services of the companies
// with their readings and their local day.
func serviceEvaluationSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "org-maintenance-evaluation", Kind: intelpg.ServiceEvaluationKind, Version: 1,
		Interval: intelpg.ServiceEvaluationEvery, Enabled: enabled, Reason: "enterprise disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}
