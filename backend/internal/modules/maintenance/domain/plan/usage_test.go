package plan

import (
	"testing"
	"time"
)

func localDate(raw string) time.Time {
	d, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		panic(err)
	}
	return d
}

// BR-MAINT-003 and BR-MAINT-009 over what the meter history answers.
func TestUseSinceAServiceComesFromTheHistory(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	day := localDate
	for name, c := range map[string]struct {
		in    ServiceUsage
		used  int64
		known bool
	}{
		"the same meter":                      {ServiceUsage{day("2026-05-10"), 120_000_000, 120_000_000, n(9_200_000), day("2026-09-21")}, 9_200_000, true},
		"a last reading before the service":   {ServiceUsage{day("2026-05-10"), 120_000_000, 119_500_000, n(9_700_000), day("2026-09-21")}, 9_200_000, true},
		"a first reading after the service":   {ServiceUsage{day("2026-05-10"), 120_000_000, 121_000_000, n(0), day("2026-06-01")}, 1_000_000, true},
		"a meter that was replaced":           {ServiceUsage{day("2026-05-10"), 120_000_000, 120_000_000, n(4_000_000), day("2026-09-21")}, 4_000_000, true},
		"a next service counted from the due": {ServiceUsage{day("2026-09-20"), 130_000_000, 128_000_000, n(500_000), day("2026-09-25")}, -1_500_000, true},
		"a gap in the meter":                  {ServiceUsage{day("2026-05-10"), 120_000_000, 120_000_000, nil, day("2026-09-21")}, 0, false},
		"no reading":                          {ServiceUsage{ServiceDay: day("2026-05-10"), Baseline: 120_000_000}, 0, false},
		"no reading after the service":        {ServiceUsage{day("2026-05-10"), 120_000_000, 119_000_000, n(0), day("2026-05-09")}, 0, false},
		"only the reading of the service":     {ServiceUsage{day("2026-05-10"), 120_000_000, 120_000_000, n(0), day("2026-05-10")}, 0, false},
		"use on the day of the service":       {ServiceUsage{day("2026-05-10"), 120_000_000, 120_040_000, n(0), day("2026-05-10")}, 40_000, true},
	} {
		if used, known := c.in.Used(); used != c.used || known != c.known {
			t.Errorf("%s: %d %v, want %d %v", name, used, known, c.used, c.known)
		}
	}
}

// BR-MAINT-003: the odometer of 193 500 km was replaced on the day of the service.
func TestAServiceKeepsTheMeterOnWhichItWasRead(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	replaced := MeterDay{Before: 193_400_000, After: 2_000, Moved: n(102_000)}
	unread := MeterDay{Before: 193_400_000, After: 2_000}
	for name, c := range map[string]struct {
		day     MeterDay
		service int64
		scale   int64
		known   bool
	}{
		"read on the meter that left":         {replaced, 193_500_000, 193_500_000, true},
		"typed a little after that meter":     {replaced, 193_510_000, 193_500_000, true},
		"read on the meter that entered":      {replaced, 1_000, 0, true},
		"one meter":                           {MeterDay{Before: 193_400_000, After: 193_500_000, Moved: n(100_000)}, 193_450_000, 0, true},
		"one meter and a value far from it":   {MeterDay{Before: 193_400_000, After: 193_500_000, Moved: n(100_000)}, 10_000_000, 0, true},
		"nobody read the meter that left":     {unread, 193_500_000, 0, false},
		"nobody read it, service after it":    {unread, 1_000, 0, true},
		"a reset to a value near the old one": {MeterDay{Before: 1_000, After: 900, Moved: n(300)}, 1_100, 400, true},
	} {
		if scale, known := c.day.Scale(c.service); scale != c.scale || known != c.known {
			t.Errorf("%s: %d %v, want %d %v", name, scale, known, c.scale, c.known)
		}
	}
}

// BR-MAINT-010: a fixed schedule goes on across a replaced meter.
func TestADueValueIsCarriedToTheMeterOfNow(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	// The last service at 184 000 km, due at 194 000 km, and 10 100 km since then.
	since := ServiceUsage{Baseline: 184_000_000, From: 184_000_000, Moved: n(10_100_000), LastDay: localDate("2026-09-21")}
	for name, c := range map[string]struct {
		use       ServiceUsage
		last, due int64
		known     bool
	}{
		"the same meter":       {since, 194_100_000, 194_000_000, true},
		"a meter from zero":    {since, 600_000, 500_000, true},
		"a gap":                {ServiceUsage{From: 184_000_000, LastDay: since.LastDay}, 600_000, 0, false},
		"nobody read a meter":  {ServiceUsage{Baseline: 184_000_000}, 0, 194_000_000, true},
		"no use since service": {ServiceUsage{From: 184_000_000, Moved: n(0), LastDay: since.LastDay}, 184_000_000, 194_000_000, true},
	} {
		if due, known := c.use.Carried(194_000_000, c.last); due != c.due || known != c.known {
			t.Errorf("%s: %d %v, want %d %v", name, due, known, c.due, c.known)
		}
	}
}

// BR-MAINT-012: 1 km in 30 days and a belt of 100 000 km is the year 10240.
func TestAnEstimateOfCenturiesAnnouncesNothing(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	read, start := localDate("2026-09-24"), localDate("2026-08-25")
	for interval, want := range map[int64]string{122_000: "2036-09-01", 123_000: "", 10_000_000: "", 100_000_000: "", 1_000_000_000_000: ""} {
		out, err := Evaluate(PlanEvalInput{Plan: PlanSpec{DistanceIntervalM: &interval, DistanceLeadM: n(1), BaselineDay: start, BaselineOdometerM: n(184_000_000)},
			EvalDay: localDate("2026-09-26"), CurrentOdoM: n(184_001_000), ReadingDay: &read, WindowStartDay: &start, WindowStartOdoM: n(184_000_000)})
		if err != nil || out.ProjectedDueDay == nil {
			t.Fatal(interval, out, err)
		}
		got := ""
		if day := AnnouncedDay(out.ProjectedDueDay, read); day != nil {
			got = day.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%d m: announced %q, want %q", interval, got, want)
		}
	}
	if AnnouncedDay(nil, read) != nil {
		t.Error("no estimate announced a day")
	}
}

// Example 4 of maintenance.md: the estimate counts from the day of the last
// reading, not from the day on which somebody looks.
func TestAProjectionCountsFromTheLastReading(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	read, start := localDate("2026-09-24"), localDate("2026-08-25")
	in := PlanEvalInput{Plan: PlanSpec{DistanceIntervalM: n(10_000_000), DistanceLeadM: n(1_000_000), BaselineDay: localDate("2026-05-10"), BaselineOdometerM: n(120_000_000)},
		EvalDay: localDate("2026-09-26"), CurrentOdoM: n(129_550_000), ReadingDay: &read, WindowStartDay: &start, WindowStartOdoM: n(125_950_000)}
	out, err := Evaluate(in)
	if err != nil || out.State != StateDue || out.ProjectedDueDay == nil || out.ProjectedDueDay.Format(time.DateOnly) != "2026-09-28" {
		t.Fatalf("projection: %+v %v", out, err)
	}
}

func TestAMeterIsSilentAfterThirtyDays(t *testing.T) {
	today := localDate("2026-09-30")
	for day, silent := range map[string]bool{"2026-09-30": false, "2026-09-01": false, "2026-08-31": true, "2026-01-01": true} {
		if Silent(localDate(day), today, 0) != silent {
			t.Errorf("last reading on %s: want silent %v", day, silent)
		}
	}
	// The company chose another limit.
	for day, silent := range map[string]bool{"2026-09-24": false, "2026-09-23": true} {
		if Silent(localDate(day), today, 7) != silent {
			t.Errorf("seven days, last reading on %s: want silent %v", day, silent)
		}
	}
}
