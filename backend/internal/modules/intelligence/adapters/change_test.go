package adapters

import (
	"fmt"
	"slices"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// IND-020: the previous period has the same number of days and ends right
// before this one starts.
func TestPreviousPeriodHasTheSameDays(t *testing.T) {
	for _, c := range [][4]string{
		{"2026-12-01", "2026-12-31", "2026-10-31", "2026-11-30"}, {"2026-12-10", "2026-12-10", "2026-12-09", "2026-12-09"},
		{"2028-03-01", "2028-03-07", "2028-02-23", "2028-02-29"}, {"2026-01-01", "2026-12-31", "2025-01-01", "2025-12-31"},
	} {
		got, err := costWindow{start: c[0], end: c[1], unit: "unit"}.before()
		if err != nil || got != (costWindow{start: c[2], end: c[3], unit: "unit"}) {
			t.Errorf("%v: %+v %v", c, got, err)
		}
	}
	for _, w := range []costWindow{{}, {start: "2026-12-01"}, {end: "2026-12-31"}, {start: "0001-01-01", end: "0001-01-02"}} {
		if got, err := w.before(); err == nil {
			t.Errorf("a period without a previous one: %+v %+v", w, got)
		}
	}
}

// IND-020, BR-KPI-006: each indicator changes against itself, by product once
// there are two, and a side without a figure gives no change.
func TestChangeComparesEachIndicatorWithItself(t *testing.T) {
	sum := func(n int64) app.KPIValueView { return expenseTotal{amount: n}.value("IND-008", "", false) }
	volume := func(bought ...intel.FuelPurchase) app.KPIValueView { return volumeValue(bought, bought) }
	diesel, ethanol := intel.FuelPurchase{Product: "DIESEL_S10", Unit: "L", State: "APPROVED", QuantityMilli: 80_000}, intel.FuelPurchase{Product: "ETHANOL", Unit: "L", State: "APPROVED", QuantityMilli: 50_000}
	more := diesel
	more.QuantityMilli = 90_000
	gas := func(n int64) intel.FuelPurchase {
		return intel.FuelPurchase{Product: "CNG", Unit: "M3", State: "APPROVED", QuantityMilli: n}
	}
	additive := func(n int64) app.KPIValueView {
		return volumeValue([]intel.FuelPurchase{{Product: additiveProduct, Unit: "L", State: "APPROVED", QuantityMilli: n}}, nil)
	}
	rate := func(km int64, product string) app.KPIValueView {
		values := consumptionValues(intel.ComputeDistanceConsumption(nil), 0, false)
		if km > 0 {
			interval := intel.RatioInterval{Product: product, DistanceM: km * 1000, QuantityMilli: 100_000, CostCentavos: 100}
			values = consumptionValues(intel.ComputeDistanceConsumption([]intel.RatioInterval{interval}), 0, false)
			addConsumptionLine(values, intel.ProductIntervals{Product: product, Intervals: []intel.RatioInterval{interval}}, false)
		}
		return values[0]
	}
	old := sum(100)
	old.MethodVersion = "earlier-method"
	for name, c := range map[string]struct {
		now, then app.KPIValueView
		want      []string
	}{
		"rise":                    {sum(150), sum(120), []string{"IND-008 - COMPUTED 25.0  150 120 centavos"}},
		"fall":                    {sum(100), sum(300), []string{"IND-008 - COMPUTED -66.7  100 300 centavos"}},
		"from nothing":            {sum(100), sum(0), []string{"IND-008 - INSUFFICIENT_DATA  ZERO_BASELINE 100 0 centavos"}},
		"another method":          {sum(100), old, []string{"IND-008 - INSUFFICIENT_DATA  METHOD_MISMATCH 100 100 centavos"}},
		"one product":             {volume(more), volume(diesel), []string{"IND-002 - COMPUTED 12.5  90000 80000 mL"}},
		"only gas":                {volume(gas(12_000)), volume(gas(10_000)), []string{"IND-002 CNG COMPUTED 20.0  12000 10000 milli_m3"}},
		"only gas, and new":       {volume(gas(12_000)), volume(), []string{"IND-002 CNG INSUFFICIENT_DATA  ZERO_BASELINE 12000 0 milli_m3"}},
		"only the additive":       {additive(9_000), additive(10_000), []string{"IND-002 ARLA_32 COMPUTED -10.0  9000 10000 mL"}},
		"a product that is new":   {volume(diesel, ethanol), volume(diesel), []string{"IND-002 DIESEL_S10 COMPUTED 0.0  80000 80000 mL", "IND-002 ETHANOL INSUFFICIENT_DATA  ZERO_BASELINE 50000 0 mL"}},
		"a product that is gone":  {volume(diesel), volume(diesel, ethanol), []string{"IND-002 DIESEL_S10 COMPUTED 0.0  80000 80000 mL", "IND-002 ETHANOL COMPUTED -100.0  0 50000 mL"}},
		"consumption":             {rate(900, "ETHANOL"), rate(1000, "ETHANOL"), []string{"IND-003 - COMPUTED -10.0  9.00 10.00 km/L"}},
		"consumption without one": {rate(900, "ETHANOL"), rate(0, ""), []string{"IND-003 - INSUFFICIENT_DATA  NO_CLOSED_INTERVAL 9.00  km/L"}},
		"two products":            {rate(900, "ETHANOL"), rate(900, "DIESEL_S10"), []string{"IND-003 DIESEL_S10 INSUFFICIENT_DATA  NO_CLOSED_INTERVAL  9.00 km/L", "IND-003 ETHANOL INSUFFICIENT_DATA  NO_CLOSED_INTERVAL 9.00  km/L"}},
		"nothing on either side":  {rate(0, ""), rate(0, ""), nil},
	} {
		var got []string
		for _, v := range changesOf(c.now, c.then) {
			product := v.Product
			if product == "" {
				product = "-"
			}
			got = append(got, fmt.Sprint(v.IndicatorID, " ", product, " ", v.Status, " ", v.Percent, " ", v.InsufficiencyReason, " ", v.CurrentValue, " ", v.PreviousValue, " ", v.Unit))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s\n got %q\nwant %q", name, got, c.want)
		}
	}
}
