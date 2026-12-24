package domain

import (
	"encoding/json"
	"slices"
	"time"
)

// Cadences and ceilings of report schedules (B-BR-EMP-857..859).
const (
	Weekly  = "WEEKLY"
	Monthly = "MONTHLY"

	// reportHour is the local hour a report is due.
	reportHour = 6

	MaxReportRecipients = 10
	MaxReportSchedules  = 20
)

// Report is one kind that can be scheduled. Code is its reference-only name in
// notices; Read is the permission of its data; Periodic reports take a period.
type Report struct {
	Kind, Code, Read string
	Periodic         bool
}

var reports = []Report{
	{Kind: "rpt.period_summary.pdf", Code: "PERIOD_SUMMARY", Read: "kpi.dashboard.read", Periodic: true},
	{Kind: "rpt.trip_logbook.pdf", Code: "TRIP_LOGBOOK", Read: "trip.trip.read"},
	{Kind: "rpt.fueling_statement.pdf", Code: "FUELING_STATEMENT", Read: "fuel.fueling.read"},
}

// Reports lists the schedulable kinds in a stable order.
func Reports() []Report { return slices.Clone(reports) }

// ReportKind looks a kind up in the closed list.
func ReportKind(kind string) (Report, bool) {
	i := slices.IndexFunc(reports, func(r Report) bool { return r.Kind == kind })
	if i < 0 {
		return Report{}, false
	}
	return reports[i], true
}

// Parameters is the export request of one period.
func (r Report) Parameters(start, end string) []byte {
	values := map[string]string{}
	if r.Periodic {
		values["period_start"], values["period_end"] = start, end
	}
	raw, _ := json.Marshal(values)
	return raw
}

// ReportCadence reports a cadence a schedule may have.
func ReportCadence(c string) bool { return c == Weekly || c == Monthly }

// periodStart is the first local day of the week (Monday) or month of at.
func periodStart(cadence string, at time.Time, zone *time.Location) time.Time {
	year, month, day := at.In(zone).Date()
	if cadence == Monthly {
		return time.Date(year, month, 1, reportHour, 0, 0, 0, zone)
	}
	back := (int(time.Date(year, month, day, 12, 0, 0, 0, zone).Weekday()) + 6) % 7
	return time.Date(year, month, day-back, reportHour, 0, 0, 0, zone)
}

func step(cadence string, from time.Time, n int) time.Time {
	if cadence == Monthly {
		return from.AddDate(0, n, 0)
	}
	return from.AddDate(0, 0, 7*n)
}

// NextReportDue is the first due instant after at. Nothing is caught up.
func NextReportDue(cadence string, at time.Time, zone *time.Location) time.Time {
	due := periodStart(cadence, at, zone)
	if !due.After(at) {
		due = step(cadence, due, 1)
	}
	return due
}

// ReportPeriod is the last complete week or month before at, as civil days.
func ReportPeriod(cadence string, at time.Time, zone *time.Location) (start, end string) {
	current := periodStart(cadence, at, zone)
	return step(cadence, current, -1).Format(time.DateOnly), current.AddDate(0, 0, -1).Format(time.DateOnly)
}
