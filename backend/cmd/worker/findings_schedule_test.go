package main

import (
	"testing"
	"time"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
)

func TestFindingDetectionRunsHourlyForEveryCompany(t *testing.T) {
	s := findingDetectionSchedule(true)
	if !s.Enabled || s.Kind != intelpg.FindingDetectionKind || s.Version != 1 || s.Interval != time.Hour {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company or a period: %v", payload)
	}
	if findingDetectionSchedule(false).Enabled {
		t.Fatal("scheduled without the enterprise switch")
	}
}

// B-BR-EMP-684, 850: once a day, and only with both switches.
func TestTenureEndRunsDailyWhenSwitchedOn(t *testing.T) {
	s := tenureEndSchedule(true)
	if !s.Enabled || s.Kind != intelpg.TenureEndKind || s.Version != 1 || s.Interval != 24*time.Hour {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company: %v", payload)
	}
	if tenureEndSchedule(false).Enabled {
		t.Fatal("scheduled without the switch")
	}
}

// B-BR-EMP-850, 851: once a day, and only with both switches.
func TestFindingEscalationRunsDailyWhenSwitchedOn(t *testing.T) {
	s := findingEscalationSchedule(true)
	if !s.Enabled || s.Kind != intelpg.FindingEscalationKind || s.Version != 1 || s.Interval != 24*time.Hour {
		t.Fatalf("schedule = %+v", s)
	}
	if payload := s.Build("any"); len(payload) != 1 || payload["version"] != 1 {
		t.Fatalf("payload names a company or a period: %v", payload)
	}
	if findingEscalationSchedule(false).Enabled {
		t.Fatal("scheduled without the switch")
	}
}
