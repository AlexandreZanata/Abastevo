package main

import (
	"testing"
	"time"

	communityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/jobs"
)

// TestJoinedWorkerRunsTheSchedulesOfBothBranches proves that the worker
// registers it.
func TestConsensusBoundaryRunsEveryFiveMinutes(t *testing.T) {
	s := consensusBoundarySchedule()
	if !s.Enabled || !s.Coalesce || s.Kind != (communityjobs.Boundary{}).Kind() || s.Version != 1 || s.Interval != 5*time.Minute {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("handler envelope changed: %v", payload)
	}
}
