package main

import (
	"time"

	communityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// consensusBoundarySchedule recomputes the prices whose votes changed weight
// or expired (6, 24 and 48 hours) without waiting for a new contribution.
func consensusBoundarySchedule() jobs.Schedule {
	return jobs.Schedule{
		Name: "consensus-boundary-every-five-minutes", Kind: communityjobs.Boundary{}.Kind(), Version: 1,
		Interval: 5 * time.Minute, Enabled: true, Coalesce: true,
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}
