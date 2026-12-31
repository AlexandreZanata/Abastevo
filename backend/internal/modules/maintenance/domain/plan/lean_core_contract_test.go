package plan

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Every 10 000 km or 180 days, whichever comes first, with the readings that a correction can leave.
func TestLeanContractScenarioMaintenance(t *testing.T) {
	type in struct {
		Reading *int64
		Day     int
	}
	type out struct {
		State   DueState
		Trigger TriggerKind
	}
	last := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	interval, lead, baseline, days, warning := int64(10_000_000), int64(1_000_000), int64(180_000_000), 180, 7
	leancontract.Replay(t, "core/scenario-maintenance", func(c in) out {
		got, err := Evaluate(PlanEvalInput{
			Plan: PlanSpec{DistanceIntervalM: &interval, DistanceLeadM: &lead, BaselineOdometerM: &baseline,
				TimeIntervalDays: &days, TimeLeadDays: &warning, BaselineDay: last},
			EvalDay: last.AddDate(0, 0, c.Day), CurrentOdoM: c.Reading,
		})
		if err != nil {
			t.Fatal(err)
		}
		if (got.RemainingM == nil) != (c.Reading == nil) {
			t.Errorf("%+v: the kilometres left do not follow the reading: %+v", c, got)
		}
		return out{State: got.State, Trigger: got.DecidingTrigger}
	})
}
