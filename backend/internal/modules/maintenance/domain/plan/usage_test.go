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
