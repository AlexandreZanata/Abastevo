package domain_test

import (
	"errors"
	"strconv"
	"testing"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessBudget.lean. Each case is one
// line and its requests in order. Like the store, the test computes the capacity
// again from the facts before every decision and appends what was accepted.
func TestLeanAccessBudget(t *testing.T) {
	defer recoverFatal(t)
	type one struct {
		Do               string
		ID, Amount, Hold int
	}
	type in struct {
		Limit    int
		Requests []one
	}
	type out struct {
		Answer    string
		Available int64
	}
	refusal := func(err error) string {
		switch {
		case errors.Is(err, budget.ErrInvalid):
			return "INVALID"
		case errors.Is(err, budget.ErrDuplicate):
			return "DUPLICATE"
		case errors.Is(err, budget.ErrHoldNotActive):
			return "HOLD_NOT_ACTIVE"
		}
		return err.Error()
	}
	s := scope(t, 1)
	leancontract.Replay(t, "access/budget", func(c in) []out {
		var (
			spent []budget.Consumption
			holds []budget.Hold
			got   []out
		)
		l := orgLine(t, s, strconv.Itoa(c.Limit))
		capacity := func() budget.Capacity { return must(budget.ComputeCapacity(s, l, spent, holds)) }
		replace := func(id int, with budget.Hold) {
			for i, h := range holds {
				if h.Reference().ID() == uuid(200+id) {
					holds[i] = with
				}
			}
		}
		for _, r := range c.Requests {
			answer := ""
			switch r.Do {
			case "RESERVE":
				result, err := budget.Reserve(s, capacity(), request(t, s, 200+r.ID, strconv.Itoa(r.Amount), budget.Tags{}))
				if err != nil {
					answer = refusal(err)
				} else if answer = string(result.Outcome()); result.Outcome() == budget.OutcomeExceeds {
					answer += " " + result.ShortfallCentavos().String()
				} else if h, ok := result.Hold(); ok {
					holds = append(holds, h)
				}
			case "POST":
				x := consumption(t, s, r.ID, strconv.Itoa(r.Amount), expense.Approved, budget.Tags{})
				var hold *budget.HoldRef
				if r.Hold != 0 {
					ref := must(budget.NewHoldRef(s, uuid(200+r.Hold)))
					hold = &ref
				}
				result, err := budget.Post(s, capacity(), x, hold)
				if err != nil {
					answer = refusal(err)
				} else if answer = string(result.Outcome()); result.Outcome() == budget.OutcomeExceeds {
					answer += " " + result.ShortfallCentavos().String()
				} else {
					spent = append(spent, x)
					if used, ok := result.ConsumedHold(); ok {
						replace(r.Hold, used)
					}
				}
			case "CLOSE":
				answer = "HOLD_NOT_ACTIVE"
				for _, h := range holds {
					if h.Reference().ID() != uuid(200+r.Hold) {
						continue
					}
					if closed, err := h.Release(); err != nil {
						answer = refusal(err)
					} else {
						answer = "CLOSED"
						replace(r.Hold, closed)
					}
				}
			}
			got = append(got, out{Answer: answer, Available: capacity().AvailableCentavos().Int64()})
		}
		return got
	})
}
