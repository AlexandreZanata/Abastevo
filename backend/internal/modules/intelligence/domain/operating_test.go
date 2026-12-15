package domain

import (
	"math"
	"testing"
)

func TestOperatingRateUsesMatchedTotalsAndRoundsOnlyAtDisplay(t *testing.T) {
	for _, tt := range []struct {
		cents, usage int64
		hours        bool
		want         string
		reason       InsufficiencyReason
	}{
		{326790, 1250000, false, "261", ""},
		{3, 2000, false, "2", ""},
		{51920, 10800, true, "17307", ""},
		{0, 400, true, "0", ""},
		{9, 0, true, "", ReasonZeroDenominator},
		{math.MaxInt64, math.MaxInt64, false, "1000", ""},
		{math.MaxInt64, 1, false, "", ReasonMethodUnsupported},
		{-5, 100, false, "", ReasonMethodUnsupported},
	} {
		got, reason := OperatingRate(tt.cents, tt.usage, tt.hours)
		if got != tt.want || reason != tt.reason {
			t.Errorf("cost %d usage %d: %s %s", tt.cents, tt.usage, got, reason)
		}
	}
}
