package main

import (
	"testing"
	"time"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
)

// B-BR-EMP-850: while the switch is off the worker queues no run of the report schedules.
func TestEmp8ReportScheduleRunsOnlyWithTheSwitch(t *testing.T) {
	if reportSchedule(false).Enabled {
		t.Fatal("queued without the switch")
	}
	s := reportSchedule(true)
	if !s.Enabled || s.Kind != intelpg.ReportScheduleKind || s.Version != 1 ||
		s.Interval <= 0 || s.Interval > time.Hour {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company or a period: %v", payload)
	}
}
