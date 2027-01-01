package plan

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Maintenance.lean.

func TestLeanEmp5ServiceRebase(t *testing.T) {
	type in struct {
		Scheduled     bool
		Interval, Due int64
		Services      []int64
	}
	leancontract.Replay(t, "emp5/service-rebase", func(c in) int64 {
		rule := RebaseActual
		if c.Scheduled {
			rule = RebaseScheduled
		}
		due := c.Due
		for _, done := range c.Services {
			due = RebaseNextMeter(due, done, c.Interval, rule)
		}
		return due
	})
}

type leanPace struct {
	Left int64
	Days int
	Used int64
}

// The vehicle is on day 100, 40 000 km after its last service.
func (c leanPace) estimate(t *testing.T) *time.Time {
	baseline, lead, odometer := int64(0), int64(1), int64(40_000_000)
	interval, window, start := odometer+c.Left, odometer-c.Used, leanDay(100-c.Days)
	got, err := Evaluate(PlanEvalInput{EvalDay: leanDay(100), CurrentOdoM: &odometer, WindowStartDay: &start,
		WindowStartOdoM: &window,
		Plan: PlanSpec{DistanceIntervalM: &interval, DistanceLeadM: &lead, BaselineOdometerM: &baseline,
			BaselineDay: leanDay(0)}})
	if err != nil {
		t.Fatal(err)
	}
	return got.ProjectedDueDay
}

func leanDaysAhead(day *time.Time) *int {
	if day == nil {
		return nil
	}
	days := int(day.Sub(leanDay(100)) / (24 * time.Hour))
	return &days
}

func TestLeanEmp5ServiceDay(t *testing.T) {
	leancontract.Replay(t, "emp5/service-day", func(c leanPace) *int { return leanDaysAhead(c.estimate(t)) })
}

func TestLeanEmp5ServiceAnnounced(t *testing.T) {
	leancontract.Replay(t, "emp5/service-announced", func(c leanPace) *int {
		return leanDaysAhead(AnnouncedDay(c.estimate(t), leanDay(100)))
	})
}

func leanKnown(v int64, known bool) *int64 {
	if !known {
		return nil
	}
	return &v
}

func TestLeanEmp5ServiceCarried(t *testing.T) {
	type in struct {
		Due, Start int64
		Moved      *int64
		Last       int64
	}
	leancontract.Replay(t, "emp5/service-carried", func(c in) *int64 {
		return leanKnown(ServiceUsage{From: c.Start, Moved: c.Moved, LastDay: leanDay(100)}.Carried(c.Due, c.Last))
	})
}

func TestLeanEmp5ServiceScale(t *testing.T) {
	type in struct {
		Before, After int64
		Moved         *int64
		Service       int64
	}
	leancontract.Replay(t, "emp5/service-scale", func(c in) *int64 {
		return leanKnown(MeterDay{Before: c.Before, After: c.After, Moved: c.Moved}.Scale(c.Service))
	})
}

// The interval of the calendar: months keep the day or stop at the last one.
func TestLeanEmp5ServiceInterval(t *testing.T) {
	type in struct {
		Base         [3]int
		Months, Days int
	}
	leancontract.Replay(t, "emp5/service-interval", func(c in) [3]int {
		// The hour of the baseline never moves the day.
		base := time.Date(c.Base[0], time.Month(c.Base[1]), c.Base[2], 23, 59, 0, 0, time.UTC)
		got := AddIntervalDay(base, &c.Months, &c.Days)
		var months, days *int
		if c.Months != 0 {
			months = &c.Months
		}
		if c.Days != 0 {
			days = &c.Days
		}
		if absent := AddIntervalDay(base, months, days); !absent.Equal(got) {
			t.Errorf("%+v: zero gives %v and nothing gives %v", c, got, absent)
		}
		return [3]int{got.Year(), int(got.Month()), got.Day()}
	})
}

func leanSecond(second int64) time.Time { return time.Unix(1_780_000_000+second, 0).UTC() }

func leanWindows(holds [][2]int64) (windows []HoldWindow) {
	for _, h := range holds {
		windows = append(windows, HoldWindow{Start: leanSecond(h[0]), End: leanSecond(h[1])})
	}
	return windows
}

func TestLeanEmp5StoppedTime(t *testing.T) {
	type in struct {
		Holds    [][2]int64
		From, To int64
	}
	leancontract.Replay(t, "emp5/stopped-time", func(c in) int64 {
		return UnavailableSeconds(leanWindows(c.Holds), leanSecond(c.From), leanSecond(c.To))
	})
}

func TestLeanEmp5ServiceTime(t *testing.T) {
	type in struct {
		Service, Stops [][2]int64
		From, To       int64
	}
	type out struct{ Active, Stopped int64 }
	leancontract.Replay(t, "emp5/service-time", func(c in) out {
		active, stopped := InServiceSeconds(leanWindows(c.Service), leanWindows(c.Stops), leanSecond(c.From), leanSecond(c.To))
		return out{active, stopped}
	})
}
