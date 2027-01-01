package plan

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanDay turns the day number of a model into a calendar day.
func leanDay(n int) time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n) }

func TestLeanContractPlanDue(t *testing.T) {
	type usage struct {
		Interval                int64
		Lead, Baseline, Current *int64
	}
	type in struct {
		Distance, Hours *usage
		Time            *struct {
			Interval int
			Lead     *int
		}
		BaselineDay, Today int
	}
	type out struct {
		Refused bool
		State   DueState
		Trigger TriggerKind
		Left    map[TriggerKind]int64
	}
	leancontract.Replay(t, "fuelings/plan-due", func(c in) out {
		request := PlanEvalInput{Plan: PlanSpec{BaselineDay: leanDay(c.BaselineDay)}, EvalDay: leanDay(c.Today)}
		if u := c.Distance; u != nil {
			request.Plan.DistanceIntervalM, request.Plan.DistanceLeadM = &u.Interval, u.Lead
			request.Plan.BaselineOdometerM, request.CurrentOdoM = u.Baseline, u.Current
		}
		if u := c.Hours; u != nil {
			request.Plan.HourIntervalS, request.Plan.HourLeadS = &u.Interval, u.Lead
			request.Plan.BaselineHourS, request.CurrentHourS = u.Baseline, u.Current
		}
		if c.Time != nil {
			request.Plan.TimeIntervalDays, request.Plan.TimeLeadDays = &c.Time.Interval, c.Time.Lead
		}
		got, err := Evaluate(request)
		if err != nil {
			return out{Refused: true}
		}
		answer := out{State: got.State, Trigger: got.DecidingTrigger, Left: map[TriggerKind]int64{}}
		if got.RemainingM != nil {
			answer.Left[TriggerDistance] = *got.RemainingM
		}
		if got.RemainingS != nil {
			answer.Left[TriggerHours] = *got.RemainingS
		}
		if got.DaysToDue != nil {
			answer.Left[TriggerTime] = int64(*got.DaysToDue)
			if !got.DueDay.Equal(leanDay(c.Today + *got.DaysToDue)) {
				t.Errorf("the due day %v is not %d days ahead", got.DueDay, *got.DaysToDue)
			}
		}
		return answer
	})
}

func TestLeanContractWorkOrderTransition(t *testing.T) {
	type in struct{ From, To WorkOrderState }
	leancontract.Replay(t, "fuelings/work-order-transition", func(c in) bool { return CanTransitionWorkOrder(c.From, c.To) })
}

func TestLeanContractQuoteReview(t *testing.T) {
	type in struct {
		State                         WorkOrderState
		Requester, Selector, Reviewer string
		Selected, Approved            *int64
		ValidUntil                    *int
		Today                         int
		Decision, Reason              string
	}
	answers := map[error]string{ErrSelfApproval: "SELF_APPROVAL", ErrStateTransition: "STATE", ErrInvalidInput: "INVALID",
		ErrQuoteRequired: "QUOTE_REQUIRED", ErrQuoteExpired: "QUOTE_EXPIRED"}
	leancontract.Replay(t, "fuelings/quote-review", func(c in) string {
		review := QuoteReview{State: c.State, Requester: c.Requester, Selector: c.Selector, Reviewer: c.Reviewer,
			Selected: c.Selected, Approved: c.Approved, Decision: c.Decision, Reason: c.Reason}
		if c.ValidUntil != nil {
			until := leanDay(*c.ValidUntil)
			review.ValidUntil = &until
		}
		// The last hour of the day still belongs to the day.
		state, err := review.Decide(leanDay(c.Today).Add(23 * time.Hour))
		if err != nil {
			return answers[err]
		}
		return string(state)
	})
}

func TestLeanContractWorkOrderTotal(t *testing.T) {
	type in struct {
		Lines []struct {
			Kind            LineKind
			Quantity, Price int64
			Invoiced        *int64
		}
		Approved       int64
		Tolerance      int
		Discount, Paid int64
	}
	type out struct {
		Refused                 bool
		Parts, Service, Ceiling int64
		Mismatch, Overrun       bool
	}
	leancontract.Replay(t, "fuelings/work-order-total", func(c in) out {
		var lines []WorkOrderLine
		for _, l := range c.Lines {
			lines = append(lines, WorkOrderLine{Kind: l.Kind, QuantityMilli: l.Quantity, UnitPriceMilli: l.Price, InvoicedCents: l.Invoiced})
		}
		got, err := EvaluateWorkOrder(lines, c.Approved, c.Tolerance, c.Discount, c.Paid)
		if err != nil {
			return out{Refused: true}
		}
		if got.SumCentavos != got.PartsCentavos+got.ServiceCentavos {
			t.Errorf("the sum %d is not of its parts", got.SumCentavos)
		}
		return out{Parts: got.PartsCentavos, Service: got.ServiceCentavos, Ceiling: got.OverrunCeiling,
			Mismatch: got.ArithmeticMismatch, Overrun: got.OverrunExceeded}
	})
}
