package main

import (
	"strings"
	"testing"
	"time"

	qorg "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPendingCompaniesPrintReferenceAndDatesOnly(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var out strings.Builder
	if err := printWaitingPilots(nil, now, &out); err != nil || out.String() != "no company is waiting for approval\n" {
		t.Fatalf("empty queue: %q %v", out.String(), err)
	}
	out.Reset()
	row := qorg.ListWaitingPilotsRow{OrgID: "7b0e2a54-0000-4000-8000-000000000001", RequestedAt: pgtype.Timestamptz{Time: now.Add(-49 * time.Hour), Valid: true}}
	if err := printWaitingPilots([]qorg.ListWaitingPilotsRow{row}, now, &out); err != nil ||
		out.String() != "organization 7b0e2a54-0000-4000-8000-000000000001 requested_at=2026-12-19T11:00:00Z waiting_days=2\n" {
		t.Fatalf("queue: %q %v", out.String(), err)
	}
	if err := runEnterprisePending([]string{"--all"}, &out); err == nil {
		t.Fatal("unknown argument accepted")
	}
}
