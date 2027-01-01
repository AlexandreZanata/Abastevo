package domain

import (
	"fmt"
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp8Days.lean: each inner list is one vehicle day after another.
func TestLeanEmp8ImportedDays(t *testing.T) {
	type in struct {
		Days [][]struct {
			ID, Reading, Segment   int64
			Imported, Timed, Valid bool
		}
	}
	leancontract.Replay(t, "emp8/imported-days", func(c in) [][2]any {
		var events []FuelMeasurement
		for day, fuelings := range c.Days {
			for _, f := range fuelings {
				event := FuelMeasurement{ID: strconv.FormatInt(f.ID, 10), AssetID: "a",
					Day: fmt.Sprintf("2026-01-%02d", day+1), Imported: f.Imported,
					Timed: f.Timed, Valid: f.Valid, Reading: f.Reading}
				if f.Segment != 0 {
					event.Segment = strconv.FormatInt(f.Segment, 10)
				}
				events = append(events, event)
			}
		}
		OrderImportedDays(events)
		got := [][2]any{}
		for _, e := range events {
			id, err := strconv.ParseFloat(e.ID, 64)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, [2]any{id, !e.Unordered})
			// An unknown order leaves no figure, whatever else the fueling has.
			e.Product, e.Unit, e.Quantity, e.SingleTank, e.Compatible = "DIESEL_S10", "L", 1, true, true
			if (e.problem(false) == ReasonImportedOrder) != e.Unordered {
				t.Errorf("%+v: %q", e, e.problem(false))
			}
		}
		return got
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp8Reports.lean. Minute 1440 is 00:00 of 2000-01-01 in the zone of the
// company.
func TestLeanEmp8ReportDue(t *testing.T) {
	origin := func(zone *time.Location) time.Time { return time.Date(1999, 12, 31, 0, 0, 0, 0, zone) }
	number := func(day string) int64 {
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		return int64(at.Sub(origin(time.UTC)) / (24 * time.Hour))
	}
	type in struct {
		Cadence, Zone  string
		Behind, Minute int64
	}
	type out struct{ Day, Minute, First, Last int64 }
	leancontract.Replay(t, "emp8/report-due", func(c in) out {
		zone, err := time.LoadLocation(c.Zone)
		if err != nil {
			t.Fatal(err)
		}
		at := origin(time.UTC).Add(time.Duration(c.Minute+c.Behind*60) * time.Minute)
		due := NextReportDue(c.Cadence, at, zone).In(zone)
		start, end := ReportPeriod(c.Cadence, at, zone)
		if due.Second() != 0 || due.Nanosecond() != 0 {
			t.Errorf("%+v is due at %s", c, due)
		}
		return out{number(due.Format(time.DateOnly)), int64(due.Hour()*60 + due.Minute()), number(start), number(end)}
	})
}

// The rights and the limits that B-BR-EMP-857 and 858 name; the run and the request read them from this list.
func TestEmp8ReportsNameTheRightOfTheirData(t *testing.T) {
	want := map[string]string{"rpt.period_summary.pdf": "kpi.dashboard.read", "rpt.trip_logbook.pdf": "trip.trip.read",
		"rpt.fueling_statement.pdf": "fuel.fueling.read"}
	got := map[string]string{}
	for _, r := range Reports() {
		got[r.Kind] = r.Read
	}
	if !maps.Equal(got, want) {
		t.Errorf("reports %v, want %v", got, want)
	}
	if MaxReportRecipients != 10 || MaxReportSchedules != 20 {
		t.Errorf("limits %d and %d, want 10 and 20", MaxReportRecipients, MaxReportSchedules)
	}
}
