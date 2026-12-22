package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// trackingWorkerHandlers composes the track processing job (EMP-GPS-005)
// with the enterprise switch; it needs only the ordinary runtime pool and
// runs on the general dispatcher (EDR-298).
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
