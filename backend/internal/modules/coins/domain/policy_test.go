package domain

import (
	"strings"
	"testing"
	"time"
)

func utc(value string) time.Time {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return at.UTC()
}

func TestCoinDayAndWeekFollowBrasilia(t *testing.T) {
	for _, tc := range []struct{ name, at, day, nextDay, monday, nextWeek string }{
		// 2026-12-20 is a Sunday; Brasília is UTC-3.
		{"last second of Sunday", "2026-12-21T02:59:59Z", "2026-12-20", "2026-12-21T03:00:00Z", "2026-12-14", "2026-12-21T03:00:00Z"},
		{"first second of Monday", "2026-12-21T03:00:00Z", "2026-12-21", "2026-12-22T03:00:00Z", "2026-12-21", "2026-12-28T03:00:00Z"},
		{"week over the year edge", "2027-01-01T15:00:00Z", "2027-01-01", "2027-01-02T03:00:00Z", "2026-12-28", "2027-01-04T03:00:00Z"},
		{"zone of the caller is ignored", "2026-12-22T01:00:00+09:00", "2026-12-21", "2026-12-22T03:00:00Z", "2026-12-21", "2026-12-28T03:00:00Z"},
		// Brazil still had daylight saving time in 2018: midnight was skipped.
		{"skipped midnight of 2018", "2018-11-04T15:00:00Z", "2018-11-04", "2018-11-05T02:00:00Z", "2018-10-29", "2018-11-05T02:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			day, nextDay := CoinDay(utc(tc.at))
			monday, nextWeek := CoinWeek(utc(tc.at))
			if got := day.Format(time.DateOnly); got != tc.day || !nextDay.Equal(utc(tc.nextDay)) {
				t.Errorf("day %s next %s", got, nextDay)
			}
			if got := monday.Format(time.DateOnly); got != tc.monday || !nextWeek.Equal(utc(tc.nextWeek)) {
				t.Errorf("week %s next %s", got, nextWeek)
			}
		})
	}
}

// B-BR-COIN-02: only a digest that cannot be mistaken for another purpose.
func TestInstallationDigest(t *testing.T) {
	const id = "6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0"
	digest := InstallationDigest(id)
	if len(digest) != 64 || strings.Contains(digest, "6f1d2c3b") || digest != InstallationDigest(id) {
		t.Fatalf("digest %q", digest)
	}
	if digest == InstallationDigest("6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f1") {
		t.Fatal("two installations share a digest")
	}
	for _, bad := range []string{"", "x", strings.ToUpper(id), id + " ", "00000000-0000-0000-0000-000000000000", strings.ReplaceAll(id, "-", "")} {
		if InstallationDigest(bad) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestTermsVersion(t *testing.T) {
	for version, want := range map[string]bool{"coins-terms-v1": true, "2026.12.22": true, "": false, "V1": false, "-v1": false, "v 1": false, strings.Repeat("a", 65): false} {
		if ValidTermsVersion(version) != want {
			t.Errorf("%q: want %v", version, want)
		}
	}
}

func TestSuspensionPeriods(t *testing.T) {
	now := utc("2026-12-22T12:00:00Z")
	week := Suspension{From: now, Until: now.Add(7 * 24 * time.Hour), Reason: SuspendedForFraud}
	forever := Suspension{From: now, Reason: SuspendedForFraud}
	if (Suspension{}).Covers(now) || week.Covers(now.Add(-time.Second)) || !week.Covers(now) ||
		!week.Covers(week.Until.Add(-time.Nanosecond)) || week.Covers(week.Until) || !forever.Covers(now.Add(10000*time.Hour)) {
		t.Fatal("suspension period")
	}
	day := Suspension{From: now, Until: now.Add(24 * time.Hour), Reason: SuspendedByTeam}
	for name, tc := range map[string]struct{ next, current, want Suspension }{
		"none before":            {day, Suspension{}, day},
		"shorter never shortens": {day, week, week},
		"longer replaces":        {week, day, week},
		"open end stays":         {week, forever, forever},
		"open end replaces":      {forever, week, forever},
		"ended one is ignored":   {day, Suspension{From: now.Add(-time.Hour), Until: now, Reason: SuspendedByTeam}, day},
		"the start stays":        {week, Suspension{From: now.Add(-time.Hour), Until: now.Add(time.Hour), Reason: SuspendedByTeam}, Suspension{From: now.Add(-time.Hour), Until: week.Until, Reason: SuspendedForFraud}},
	} {
		if got := tc.next.Longest(tc.current, now); got != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// B-BR-COIN-07, -13: a stored suspension stops a command whose clock is
// earlier, and the end of a suspension forgives nothing made during it.
func TestSuspensionInForceLiftedAndReplaced(t *testing.T) {
	now := utc("2026-12-22T12:00:00Z")
	day := Suspension{From: now, Until: now.Add(24 * time.Hour), Reason: SuspendedByTeam}
	if (Suspension{}).InForce(now) || !day.InForce(now.Add(-time.Second)) || !day.InForce(now) || day.InForce(day.Until) || !(Suspension{From: now}).InForce(now.Add(10000*time.Hour)) {
		t.Fatal("suspension in force")
	}
	later := now.Add(time.Hour)
	lifted := Suspension{From: now, Until: later, Reason: SuspendedByTeam}
	for name, tc := range map[string]struct {
		held Suspension
		at   time.Time
		want Suspension
	}{
		"in force":                   {day, later, lifted},
		"without an end":             {Suspension{From: now, Reason: SuspendedByTeam}, later, lifted},
		"microseconds of PostgreSQL": {day, later.Add(999), lifted},
		"twice":                      {lifted, later.Add(time.Hour), lifted},
		"after its end":              {day, day.Until.Add(time.Hour), day},
		"in the same instant":        {day, now.Add(999), Suspension{}},
		"before its start":           {day, now.Add(-time.Second), Suspension{}},
		"none":                       {Suspension{}, now, Suspension{}},
	} {
		if got := tc.held.Lifted(tc.at); got != tc.want {
			t.Errorf("lift, %s: %+v", name, got)
		}
	}
	if !lifted.Covers(now.Add(time.Minute)) || lifted.Covers(later) || lifted.InForce(later) {
		t.Error("a lifted suspension lost its interval")
	}
	next := Suspension{From: later, Until: later.Add(time.Hour), Reason: SuspendedByTeam}
	if got := next.Replacing(day, later); got.From != now || got.Until != next.Until {
		t.Errorf("replaced: %+v", got)
	}
	if got := next.Replacing(lifted, later); got != next {
		t.Errorf("after an ended one: %+v", got)
	}
}

// The city goal counts Monday 00:00 to Monday 00:00 in Brasília (B-BR-COIN-21).
func TestWeekBounds_COIN21(t *testing.T) {
	monday := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct{ at, start time.Time }{
		"first instant":      {monday, monday},
		"last instant":       {monday.Add(7*24*time.Hour - 1), monday},
		"Sunday night":       {monday.Add(-time.Second), monday.Add(-7 * 24 * time.Hour)},
		"week over New Year": {time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), monday.Add(7 * 24 * time.Hour)},
	} {
		start, end := WeekBounds(tc.at)
		if !start.Equal(tc.start) || !end.Equal(tc.start.Add(7*24*time.Hour)) {
			t.Errorf("%s: %s to %s", name, start, end)
		}
	}
}
