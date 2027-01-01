package period_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain/period"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Period.lean.

func TestLeanEmp2PeriodMonth(t *testing.T) {
	type in struct {
		Month string
		Days  []string
	}
	type out struct {
		Month         bool
		Holds, Inside []bool
	}
	leancontract.Replay(t, "emp2/period-month", func(c in) out {
		month, err := period.ParseMonth(c.Month)
		got := out{Month: err == nil}
		for _, day := range c.Days {
			got.Holds = append(got.Holds, month.Contains(day))
			// Year 10000 has one more digit, so the end of 9999-12 is compared by its length.
			end := month.End()
			got.Inside = append(got.Inside, err == nil && month.Start() <= day && (day < end || len(day) < len(end)))
		}
		return got
	})
}

func TestLeanEmp2PeriodCommand(t *testing.T) {
	type in struct {
		State              period.State
		Revision, Expected int64
		Action             period.Action
		Reason             string
	}
	type out struct {
		Error, Authority, Reason string
		Kind                     period.Kind
		From, To                 period.State
		Revision                 int64
	}
	refusals := map[error]string{
		period.ErrInvalid: "INVALID", period.ErrConflict: "CONFLICT", period.ErrTransition: "TRANSITION",
		period.ErrReasonRequired: "REASON_REQUIRED", period.ErrReasonInvalid: "REASON_INVALID",
	}
	leancontract.Replay(t, "emp2/period-command", func(c in) out {
		next, err := period.Decide(period.Head{State: c.State, Revision: c.Revision},
			period.Command{Action: c.Action, Expected: c.Expected, Reason: c.Reason})
		if err != nil {
			for refusal, code := range refusals {
				if errors.Is(err, refusal) {
					return out{Error: code}
				}
			}
			t.Fatal(err)
		}
		if next.Validate() != nil || next.After().Validate() != nil {
			t.Errorf("%+v: the transition would not be stored: %+v", c, next)
		}
		return out{Kind: next.Kind, From: next.From, To: next.To, Revision: next.Revision, Authority: next.Authority, Reason: next.Reason}
	})
}
