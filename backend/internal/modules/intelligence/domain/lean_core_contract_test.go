package domain

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractPriceDifference(t *testing.T) {
	type in struct {
		Quantity, Paid                int64
		Reference                     *int64
		SameProduct, SameUnit         bool
		Place, City                   bool
		Age, MaxAge                   int
		Stations, MinStations         int
		Condition, ReferenceCondition string
	}
	type out struct {
		Reason               string
		Expected, Difference *int64
	}
	leancontract.Replay(t, "core/price-difference", func(c in) out {
		input := PriceComparisonInput{
			FuelingProduct: "DIESEL_S10", FuelingUnit: "L", PlaceKnown: c.Place, PlaceRule: "SAME_STATION",
			FuelingCondition: c.Condition, QuantityMilli: c.Quantity, PaidCents: c.Paid,
			ReferenceSource: "ANP", ReferenceProduct: "ETHANOL", ReferenceUnit: "M3",
			ReferenceCondition: c.ReferenceCondition, ReferenceAgeDays: c.Age, MaxAgeDays: c.MaxAge,
			CoverageStations: c.Stations, MinCoverageStations: c.MinStations,
		}
		if c.City {
			input.PlaceRule = "SAME_MUNICIPALITY"
		}
		if c.SameProduct {
			input.ReferenceProduct = input.FuelingProduct
		}
		if c.SameUnit {
			input.ReferenceUnit = input.FuelingUnit
		}
		if c.Reference != nil {
			input.HasReference, input.ReferencePriceMilli = true, *c.Reference
		}
		got := EvaluatePriceComparison(input)
		if got.ReferenceSource != "ANP" || got.MethodologyVersion == "" {
			t.Errorf("%+v: the result does not name its source and method", c)
		}
		if got.Status != "COMPUTED" {
			if got.ReferenceCents != 0 || got.DifferenceCents != 0 || got.DifferencePerUnitMilli != 0 || got.ReferenceUnitMilli != 0 {
				t.Errorf("%+v: an amount without a reference: %+v", c, got)
			}
			return out{Reason: string(got.Reason)}
		}
		return out{Reason: string(got.Reason), Expected: &got.ReferenceCents, Difference: &got.DifferenceCents}
	})
}

// The whole path of one vehicle: fuelings, spans, closed intervals and the figure that is shown.
func TestLeanContractScenarioConsumption(t *testing.T) {
	type in struct{ Events []FuelMeasurement }
	type out struct {
		Reason                 InsufficiencyReason
		Usage, Quantity, Cents int64
		Shown                  string
		Rate                   int64
	}
	leancontract.Replay(t, "core/scenario-consumption", func(c in) out {
		intervals, _ := ClosedIntervals(c.Events)
		got := ComputeDistanceConsumption(intervals)
		if got.Status != "COMPUTED" {
			if got.KmPerUnit2DP != "" || got.CentsPerKmRounded != 0 {
				t.Errorf("a figure without a closed interval: %+v", got)
			}
			return out{Reason: got.Reason, Shown: "0"}
		}
		shown := strings.TrimLeft(strings.Replace(got.KmPerUnit2DP, ".", "", 1), "0")
		if shown == "" {
			shown = "0"
		}
		return out{Usage: got.DistanceM, Quantity: got.QuantityMilli, Cents: got.CostCentavos, Shown: shown, Rate: got.CentsPerKmRounded}
	})
}
