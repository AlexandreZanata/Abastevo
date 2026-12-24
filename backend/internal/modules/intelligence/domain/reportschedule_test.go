package domain

import (
	"testing"
	"time"
)

// B-BR-EMP-857, 859: due instants and the period one report covers.
func TestReportCalendar(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	at := func(raw string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", raw, zone)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		cadence, now, next, start, end string
	}{
		{"WEEKLY", "2026-12-23 10:00", "2026-12-28 06:00", "2026-12-14", "2026-12-20"},
		{"WEEKLY", "2026-12-28 05:59", "2026-12-28 06:00", "2026-12-21", "2026-12-27"},
		{"WEEKLY", "2026-12-28 06:00", "2027-01-04 06:00", "2026-12-21", "2026-12-27"},
		// Three missed weeks give the last complete one.
		{"WEEKLY", "2027-01-21 12:00", "2027-01-25 06:00", "2027-01-11", "2027-01-17"},
		// Sunday belongs to the week that is not complete yet.
		{"WEEKLY", "2027-01-24 23:00", "2027-01-25 06:00", "2027-01-11", "2027-01-17"},
		{"MONTHLY", "2026-12-31 23:00", "2027-01-01 06:00", "2026-11-01", "2026-11-30"},
		{"MONTHLY", "2027-01-01 06:00", "2027-02-01 06:00", "2026-12-01", "2026-12-31"},
		{"MONTHLY", "2028-03-15 08:00", "2028-04-01 06:00", "2028-02-01", "2028-02-29"},
	} {
		now := at(c.now).UTC()
		if got := NextReportDue(c.cadence, now, zone); !got.Equal(at(c.next)) {
			t.Errorf("%s at %s: next %s", c.cadence, c.now, got.In(zone))
		}
		if start, end := ReportPeriod(c.cadence, now, zone); start != c.start || end != c.end {
			t.Errorf("%s at %s: period %s..%s", c.cadence, c.now, start, end)
		}
	}
	// The company zone decides the day: 02:00 UTC of day 1 is still May.
	if start, _ := ReportPeriod("MONTHLY", time.Date(2027, 6, 1, 2, 0, 0, 0, time.UTC), zone); start != "2027-04-01" {
		t.Error("zone ignored", start)
	}
}

// B-BR-EMP-857: a closed list, and only the summary takes a period.
func TestReportKinds(t *testing.T) {
	for kind, want := range map[string]string{
		"rpt.period_summary.pdf":    `{"period_end":"2026-12-20","period_start":"2026-12-14"}`,
		"rpt.trip_logbook.pdf":      `{}`,
		"rpt.fueling_statement.pdf": `{}`,
	} {
		got, ok := ReportKind(kind)
		if !ok || got.Code == "" || got.Read == "" || string(got.Parameters("2026-12-14", "2026-12-20")) != want {
			t.Error(kind, ok, got)
		}
	}
	for _, kind := range []string{"", "org.full_export.zip", "fin.accounting_cash.csv", "RPT.PERIOD_SUMMARY.PDF"} {
		if _, ok := ReportKind(kind); ok {
			t.Error("admitted", kind)
		}
	}
	for cadence, want := range map[string]bool{"WEEKLY": true, "MONTHLY": true, "DAILY": false, "weekly": false, "": false} {
		if ReportCadence(cadence) != want {
			t.Error("cadence", cadence)
		}
	}
}
