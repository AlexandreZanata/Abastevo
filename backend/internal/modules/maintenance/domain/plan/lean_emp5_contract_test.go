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

func TestLeanEmp5StoppedTime(t *testing.T) {
	type in struct {
		Holds    [][2]int64
		From, To int64
	}
	at := func(second int64) time.Time { return time.Unix(1_780_000_000+second, 0).UTC() }
	leancontract.Replay(t, "emp5/stopped-time", func(c in) int64 {
		var windows []HoldWindow
		for _, h := range c.Holds {
			windows = append(windows, HoldWindow{Start: at(h[0]), End: at(h[1])})
		}
		return UnavailableSeconds(windows, at(c.From), at(c.To))
	})
}
