package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Finding.lean.

func TestLeanEmp6FindingLimits(t *testing.T) {
	leancontract.Replay(t, "emp6/finding-limits", func(v []int64) [][]string {
		settings := FindingSettings{DuplicateWindowMinutes: int(v[0]), MaxSpeedKmh: int(v[1]),
			TankTolerancePercent: int(v[2]), OutlierThresholdPercent: int(v[3]),
			DocQtyTolerancePercent: int(v[4]), DocDateToleranceDays: int(v[5]), PriceThresholdPercent: int(v[6]),
			PriceMinDiffCents: v[7], LateEntryDays: int(v[8])}
		shown := [][]string{}
		for _, l := range settings.Limits() {
			shown = append(shown, []string{l.Name, fmt.Sprint(l.Value), fmt.Sprint(l.Min), fmt.Sprint(l.Max)})
		}
		return shown
	})
	first := []int64{}
	for _, l := range DefaultFindingSettings().Limits() {
		first = append(first, l.Value)
	}
	// The first case of the model is the values that a company has before it changes any.
	if want := []int64{30, 150, 5, 20, 1, 1, 5, 1000, 7}; fmt.Sprint(first) != fmt.Sprint(want) {
		t.Errorf("the defaults are %v, the contract %v", first, want)
	}
}

func TestLeanEmp6FindingTypes(t *testing.T) {
	leancontract.Replay(t, "emp6/finding-types", func(chosen []string) []FindingType {
		enabled, err := EnabledFindingTypes(chosen)
		if err != nil && (enabled != nil || !errors.Is(err, ErrThresholdOutOfRange)) {
			t.Errorf("%v: %v %v", chosen, enabled, err)
		}
		return enabled
	})
}
