package main

import (
	"testing"
	"time"

	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
)

func TestTrackingRetentionRunsHourlyForEveryCompany(t *testing.T) {
	s := trackingRetentionSchedule(true)
	if !s.Enabled || s.Kind != trackingapp.RetentionKind || s.Version != 1 || s.Interval != time.Hour {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company or a period: %v", payload)
	}
	if trackingRetentionSchedule(false).Enabled {
		t.Fatal("scheduled without the enterprise switch")
	}
}

func TestTrackingSilenceScheduleCoalescesMissedMinutesWithoutCompanyData(t *testing.T) {
	s := trackingSilenceSchedule(true)
	if !s.Enabled || s.Kind != trackingpg.SilenceKind || s.Version != 1 || s.Interval != time.Minute || !s.Coalesce {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company or a period: %v", payload)
	}
	if trackingSilenceSchedule(false).Enabled {
		t.Fatal("scheduled without the enterprise switch")
	}
}
