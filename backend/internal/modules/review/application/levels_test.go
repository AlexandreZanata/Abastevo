package application

import (
	"errors"
	"testing"
)

func TestApprovalLimitsAreOrderedAndBounded(t *testing.T) {
	for _, limits := range []ApprovalLimits{{}, {Second: 1}, {Second: 50_000, Third: 50_001}, {Second: 1, Third: maxApprovalLimit}} {
		if err := limits.Validate(); err != nil {
			t.Errorf("%+v: %v", limits, err)
		}
	}
	for _, limits := range []ApprovalLimits{{Second: -1}, {Third: -1}, {Third: 1}, {Second: 50_000, Third: 50_000}, {Second: 50_000, Third: 49_999}, {Second: maxApprovalLimit + 1}, {Second: 1, Third: maxApprovalLimit + 1}} {
		if err := limits.Validate(); !errors.Is(err, ErrPolicyInvalid) {
			t.Errorf("%+v was accepted", limits)
		}
	}
}

// B-BR-EMP-752: a later approval keeps the lowest amount given or lowers it.
func TestLaterApprovalNeverRaisesTheAmount(t *testing.T) {
	const submitted = 74_200
	for _, test := range []struct {
		approved, lowest int64
		want             bool
	}{
		{0, 0, true}, {70_000, 0, true}, {1, 0, true},
		{70_000, 70_000, true}, {69_999, 70_000, true}, {1, 1, true},
		{70_001, 70_000, false}, {74_199, 70_000, false},
		// Without an amount it is in full, which is above any lower one.
		{0, 70_000, false}, {0, 74_199, false}, {2, 1, false},
	} {
		source := ApprovalSource{Kind: ExpenseApproval, Amount: submitted, Approved: test.approved}
		if got := source.KeepsLowest(test.lowest); got != test.want {
			t.Errorf("%d after %d: %v", test.approved, test.lowest, got)
		}
	}
}
