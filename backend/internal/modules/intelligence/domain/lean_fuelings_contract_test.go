package domain

import (
	"math/big"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanTail struct {
	OpenedBy string
	Reason   InsufficiencyReason
	Fuelings int
}

type leanSpan struct {
	OpenedBy, ClosedBy, AssetID, Product string
	InPeriod, Imported                   bool
	Reason                               InsufficiencyReason
	OpeningReading, ClosingReading       int64
	Usage, QuantityMilli, CostCentavos   int64
	Fuelings                             int
}

func TestLeanContractConsumptionSpans(t *testing.T) {
	type in struct {
		Hours  bool
		Events []FuelMeasurement
	}
	type out struct {
		Spans    []leanSpan
		Measured []string
		Excluded int
		Tails    map[string]leanTail
	}
	leancontract.Replay(t, "fuelings/consumption-spans", func(c in) out {
		spans, tails := ConsumptionSpans(c.Events, c.Hours)
		answer := out{Spans: []leanSpan{}, Measured: []string{}, Tails: map[string]leanTail{}}
		for _, s := range spans {
			if s.HourMeter != c.Hours {
				t.Errorf("span of %s changed its basis", s.OpenedBy)
			}
			answer.Spans = append(answer.Spans, leanSpan{s.OpenedBy, s.ClosedBy, s.AssetID, s.Product, s.InPeriod, s.Imported,
				s.Reason, s.OpeningReading, s.ClosingReading, s.Usage, s.QuantityMilli, s.CostCentavos, s.Fuelings})
		}
		for asset, tail := range tails {
			answer.Tails[asset] = leanTail(tail)
		}
		closed := ClosedIntervals
		if c.Hours {
			closed = ClosedHourIntervals
		}
		intervals, excluded := closed(c.Events)
		answer.Excluded = excluded
		for _, i := range intervals {
			answer.Measured = append(answer.Measured, i.ClosedBy)
			// The summary receives what the span measured, on its own basis.
			for _, s := range spans {
				usage := i.DistanceM
				if c.Hours {
					usage = i.HourSeconds
				}
				if s.ClosedBy == i.ClosedBy && (usage != s.Usage || i.QuantityMilli != s.QuantityMilli || i.CostCentavos != s.CostCentavos) {
					t.Errorf("interval %s is not its span", i.ClosedBy)
				}
			}
		}
		return answer
	})
}

func TestLeanContractConsumptionRatio(t *testing.T) {
	type in struct {
		Hours     bool
		Intervals []struct {
			Product                string
			Usage, Quantity, Cents int64
		}
	}
	type out struct {
		Reason                 InsufficiencyReason
		Usage, Quantity, Cents int64
		Shown                  string
		Rate                   int64
		Count                  int
		Small                  bool
	}
	hundredths := func(text string) string {
		v, ok := new(big.Int).SetString(strings.Replace(text, ".", "", 1), 10)
		if !ok || len(text)-strings.Index(text, ".") != 3 {
			t.Fatalf("ratio %q has no two decimals", text)
		}
		return v.String()
	}
	leancontract.Replay(t, "fuelings/consumption-ratio", func(c in) out {
		var intervals []RatioInterval
		for _, i := range c.Intervals {
			interval := RatioInterval{Product: i.Product, QuantityMilli: i.Quantity, CostCentavos: i.Cents, DistanceM: i.Usage}
			if c.Hours {
				interval.DistanceM, interval.HourSeconds = 0, i.Usage
			}
			intervals = append(intervals, interval)
		}
		if c.Hours {
			got := ComputeHourConsumption(intervals)
			if got.Status != "COMPUTED" {
				return out{Reason: got.Reason}
			}
			return out{Usage: got.HourSeconds, Quantity: got.QuantityMilli, Cents: got.CostCentavos, Shown: hundredths(got.LitresPerHour2DP),
				Rate: got.CentsPerHourRounded, Count: got.SampleCount, Small: got.SmallSample}
		}
		got := ComputeDistanceConsumption(intervals)
		if got.Status != "COMPUTED" {
			return out{Reason: got.Reason}
		}
		if got.KmPerUnitRat != big.NewRat(got.DistanceM, got.QuantityMilli).RatString() {
			t.Errorf("the exact ratio %s is not %d/%d", got.KmPerUnitRat, got.DistanceM, got.QuantityMilli)
		}
		return out{Usage: got.DistanceM, Quantity: got.QuantityMilli, Cents: got.CostCentavos, Shown: hundredths(got.KmPerUnit2DP),
			Rate: got.CentsPerKmRounded, Count: got.SampleCount, Small: got.SmallSample}
	})
}
