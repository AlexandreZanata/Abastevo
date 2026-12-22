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
