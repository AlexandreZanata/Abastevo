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

// The vehicle is on day 100, 40 000 km after its last service.
func TestLeanEmp5ServiceDay(t *testing.T) {
	type in struct {
		Left int64
		Days int
		Used int64
	}
	leancontract.Replay(t, "emp5/service-day", func(c in) *int {
		baseline, lead, odometer := int64(0), int64(1), int64(40_000_000)
		interval, window, start := odometer+c.Left, odometer-c.Used, leanDay(100-c.Days)
		got, err := Evaluate(PlanEvalInput{EvalDay: leanDay(100), CurrentOdoM: &odometer, WindowStartDay: &start,
			WindowStartOdoM: &window,
			Plan: PlanSpec{DistanceIntervalM: &interval, DistanceLeadM: &lead, BaselineOdometerM: &baseline,
				BaselineDay: leanDay(0)}})
		if err != nil {
			t.Fatal(err)
		}
		if got.ProjectedDueDay == nil {
			return nil
		}
		days := int(got.ProjectedDueDay.Sub(leanDay(100)) / (24 * time.Hour))
		return &days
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
