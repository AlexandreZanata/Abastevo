package plan_test

import (
	"errors"
	p "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/plan"
	"testing"
	"time"
)

func TestWorkOrderDecisionRequiresASelectedRevisionAndIndependentReviewer(t *testing.T) {
	amount := int64(1200)
	changed := int64(1500)
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	valid := now.Add(24 * time.Hour)
	later := valid.Add(time.Hour * 48)
	in := p.QuoteReview{State: p.WOStateQuoted, Requester: "one", Selector: "two", Reviewer: "three", Selected: &amount, ValidUntil: &valid, Decision: "APPROVE"}
	if state, err := in.Decide(now); err != nil || state != p.WOStateApproved {
		t.Fatal(state, err)
	}
	for _, tc := range []struct {
		change func(*p.QuoteReview)
		want   error
	}{
		{func(v *p.QuoteReview) { v.Reviewer = "two" }, p.ErrSelfApproval},
		{func(v *p.QuoteReview) { v.Reviewer = "one" }, p.ErrSelfApproval},
		{func(v *p.QuoteReview) { v.Selector = "" }, p.ErrQuoteRequired},
		{func(v *p.QuoteReview) { v.Selected = nil }, p.ErrQuoteRequired},
		{func(v *p.QuoteReview) { v.Approved = &changed }, p.ErrInvalidInput},
		{func(v *p.QuoteReview) { v.Decision = "REJECT"; v.Reason = " " }, p.ErrInvalidInput},
		{func(v *p.QuoteReview) { v.Decision = "RETURN"; v.Reason = " " }, p.ErrInvalidInput},
	} {
		row := in
		tc.change(&row)
		if _, err := row.Decide(now); !errors.Is(err, tc.want) {
			t.Fatal(err, tc.want)
		}
	}
	if _, err := in.Decide(later); !errors.Is(err, p.ErrQuoteExpired) {
		t.Fatal("expired quote", err)
	}
	in.Decision, in.Reason = "REJECT", "Synthetic decision"
	for _, state := range []p.WorkOrderState{p.WOStateApproved, p.WOStateScheduled, p.WOStateInExecution, p.WOStateCompleted, p.WOStateClosed, p.WOStateCancelled, p.WOStateRejected} {
		in.State = state
		if _, err := in.Decide(now); !errors.Is(err, p.ErrStateTransition) {
			t.Fatal("rejected after decision", state, err)
		}
	}
	in.State = p.WOStateRequested
	in.Selector = ""
	if state, err := in.Decide(now); err != nil || state != p.WOStateRejected {
		t.Fatal(state, err)
	}
}
