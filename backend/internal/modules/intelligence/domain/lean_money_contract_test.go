package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractRatio(t *testing.T) {
	type interval struct {
		Product               string
		Usage, Quantity, Cost int64
	}
	type in struct {
		Hours     bool
		Intervals []interval
	}
	type out struct {
		Reason, Exact, Shown, PerHundred string
		Usage, Quantity, Cost, Centavos  int64
		Count                            int
		Small                            bool
	}
	leancontract.Replay(t, "money/ratio", func(c in) out {
		intervals := make([]RatioInterval, len(c.Intervals))
		for i, one := range c.Intervals {
			intervals[i] = RatioInterval{Product: one.Product, QuantityMilli: one.Quantity, CostCentavos: one.Cost}
			if c.Hours {
				intervals[i].HourSeconds = one.Usage
			} else {
				intervals[i].DistanceM = one.Usage
			}
		}
		got := ConsumptionSummary{}
		if c.Hours {
			got = ComputeHourConsumption(intervals)
		} else {
			got = ComputeDistanceConsumption(intervals)
		}
		if (got.Status == "COMPUTED") != (got.Reason == "") {
			t.Errorf("%+v: status %q with reason %q", c, got.Status, got.Reason)
		}
		// Only the basis that was asked has a figure, so the sums and the
		// joined texts show a value in the wrong one.
		return out{Reason: string(got.Reason), Usage: got.DistanceM + got.HourSeconds, Quantity: got.QuantityMilli,
			Cost: got.CostCentavos, Exact: got.KmPerUnitRat + got.LitresPerHourRat,
			Shown:      got.KmPerUnit2DP + got.LitresPerHour2DP,
			PerHundred: got.LitresPer100Km2DP, Centavos: got.CentsPerKmRounded + got.CentsPerHourRounded,
			Count: got.SampleCount, Small: got.SmallSample}
	})
}
