package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// trackingWorkerHandlers registers processing, retention and signal
// monitoring with the general dispatcher behind the enterprise switch.
func trackingWorkerHandlers(enabled bool, pool *pgxpool.Pool) ([]jobs.Handler, error) {
	return enterprisesuite.TrackingHandlers(enterprisesuite.Options{Enabled: enabled, Pool: pool})
}

// trackingRetentionSchedule deletes expired positions of every company
// hour (BR-GPS-035..036, B-BR-EMP-649).
func trackingRetentionSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "org-tracking-retention-hourly", Kind: trackingapp.RetentionKind, Version: 1,
		Interval: time.Hour, Enabled: enabled, Reason: "enterprise disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}

// Silence detection does not depend on a manager keeping the panel open.
func trackingSilenceSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{Name: "org-tracking-silence-minute", Kind: trackingpg.SilenceKind, Version: 1, Interval: time.Minute,
		Enabled: enabled, Coalesce: true, Reason: "enterprise disabled by configuration",
		Build: func(string) map[string]any { return map[string]any{"version": 1} }}
}
