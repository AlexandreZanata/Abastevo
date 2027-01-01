package adapters

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// panelLimit is what the company panel reads of this answer, also in a tab that
// was opened before the release. A larger one makes every figure unavailable.
const panelLimit = 64 << 10

// largestOverview builds the longest answer that the company can get: every
// product, every reason, the longest numbers, and 500 vehicles without a usage
// by distance and by hours. Nothing stores a price comparison yet.
func largestOverview(name, identifier string, compare bool) app.KPIOverviewView {
	units := map[string]string{"CNG": "M3", "ELECTRICITY": "KWH"}
	products := []string{additiveProduct, "CNG", "DIESEL_S10", "DIESEL_S500", "ELECTRICITY", "ETHANOL", "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM_GRADE", "GASOLINE_REGULAR"}
	excluded := map[intel.InsufficiencyReason]int{}
	for _, reason := range []intel.InsufficiencyReason{intel.ReasonPendingReview, intel.ReasonDeclaredGap, intel.ReasonReadingMissing, intel.ReasonReadingSuspect, intel.ReasonReadingOrder, intel.ReasonMeterChanged,
		intel.ReasonMixedProducts, intel.ReasonProductNotAccepted, intel.ReasonSharedUsage, intel.ReasonCNGUnsupported, intel.ReasonMethodUnsupported, intel.ReasonTankGroupNotAnchored} {
		excluded[reason] = 9_999_999
	}
	var purchases []intel.FuelPurchase
	for _, product := range products {
		unit := "L"
		if units[product] != "" {
			unit = units[product]
		}
		for _, state := range []string{"APPROVED", "SUBMITTED", "RETURNED", "REJECTED", "CANCELLED", "VOIDED"} {
			purchases = append(purchases, intel.FuelPurchase{Product: product, Unit: unit, State: state, QuantityMilli: math.MaxInt64})
		}
	}
	values := []app.KPIValueView{volumeValue(purchases, purchases)}
	for _, hours := range []bool{false, true} {
		values = append(values, consumptionValues(intel.ConsumptionSummary{Status: "INSUFFICIENT_DATA", Reason: intel.ReasonMethodUnsupported}, math.MaxInt64, hours)...)
	}
	for _, product := range products {
		if product == additiveProduct {
			continue
		}
		for _, hours := range []bool{false, true} {
			span := intel.RatioInterval{Product: product, QuantityMilli: 999_999_999_999_989, CostCentavos: 999_999_999_999_999, DistanceM: 999_999_999_999_937}
			if hours {
				span.DistanceM, span.HourSeconds = 0, 999_999_999_999_937
			}
			addConsumptionLine(values, intel.ProductIntervals{Product: product, Intervals: []intel.RatioInterval{span}, Excluded: excluded}, hours)
		}
	}
	rates := observedUsage{}.indicators(expenseTotal{})
	for i := range 500 {
		a := intelligence.MeasuredAssetsRow{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i), Name: name, Identifier: identifier}
		leaveOut(&rates[2], a, "NO_DISTANCE_BASIS")
		leaveOut(&rates[3], a, "NO_HOUR_BASIS")
	}
	values = append(values, rates...)
	basis := &app.KPIBasisView{PeriodStart: "2026-12-01", PeriodEnd: "2026-12-31", TimeZone: "America/Argentina/Buenos_Aires", ComputedAt: time.Date(2026, 12, 31, 1, 2, 3, 123456000, time.UTC)}
	if compare {
		change := app.KPIValueView{IndicatorID: "IND-020", NamePT: "Variação", Status: "INSUFFICIENT_DATA"}
		for _, v := range values {
			change.Changes = append(change.Changes, changesOf(v, v)...)
		}
		values, basis.PreviousStart, basis.PreviousEnd = append(values, change), "2026-10-31", "2026-11-30"
	} else {
		// The queues are in the answer of the whole company without a period.
		for _, id := range []string{"IND-013", "IND-014", "IND-015", "IND-019"} {
			var groups []app.KPIGroupView
			for range 12 {
				groups = append(groups, app.KPIGroupView{Kind: "PARTIALLY_ALLOCATED", Severity: "MEDIUM", Returned: true, Count: 9_999_999, OldestSeconds: 999_999_999})
			}
			values = append(values, waiting(id, "Envios offline aguardando decisão", groups))
		}
	}
	out := completeOverview(app.KPIOverviewQuery{Dimension: "ORG"}, values, []app.PriceComparisonView{}, compare)
	out.Basis = basis
	return out
}

// IND-009, IND-010: the vehicles left out are named only while the answer stays
// inside what the panel reads; the count always has all of them.
func TestLargestOverviewFitsThePanel(t *testing.T) {
	for name, c := range map[string]struct {
		asset, identifier string
		compare           bool
		listed            int
	}{
		"common names":                 {"Caminhão Volvo 01", "ABC1D23", false, listedAssets},
		"common names, with a change":  {"Caminhão Volvo 01", "ABC1D23", true, listedAssets},
		"longest names":                {strings.Repeat("&", 80), strings.Repeat("&", 20), false, 10},
		"longest names, with a change": {strings.Repeat("&", 80), strings.Repeat("&", 20), true, 10},
	} {
		overview := largestOverview(c.asset, c.identifier, c.compare)
		raw, err := json.Marshal(map[string]any{"overview": overview, "data_mode": "SYNTHETIC"})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d bytes", name, len(raw))
		if len(raw) > panelLimit {
			t.Errorf("%s: %d bytes, the panel reads %d", name, len(raw), panelLimit)
		}
		for _, v := range overview.Values {
			if v.IndicatorID != "IND-009" && v.IndicatorID != "IND-010" {
				continue
			}
			if v.LeftOutCount != 500 || len(v.LeftOut) != c.listed {
				t.Errorf("%s: %s names %d of %d", name, v.IndicatorID, len(v.LeftOut), v.LeftOutCount)
			}
		}
	}
}

// IND-016 must leave room for the signed parts and preserve the population
// even if the tab cannot receive all fifty examples with the other figures.
func TestPriceExamplesFitWithAllFigures(t *testing.T) {
	for _, compare := range []bool{true, false} {
		overview := largestOverview(strings.Repeat("&", 80), strings.Repeat("&", 20), compare)
		price := app.KPIValueView{IndicatorID: "IND-016", NamePT: "Diferença em relação à referência (1234 de 2345 comparados)", Status: "COMPUTED", ReferenceSource: "COMMUNITY", DisplayValue: "-1", PositiveCentavos: "999999999999999", NegativeCentavos: "-1000000000000000", ApprovedCount: 1234, ExcludedCount: 1111}
		overview.Values = append(overview.Values, price)
		for i := range 50 {
			id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
			overview.PriceComparisons = append(overview.PriceComparisons, app.PriceComparisonView{ID: id, FuelingID: id, ReferenceSource: "COMMUNITY", MethodologyVersion: "price-comparison-v1", Status: "COMPUTED", Product: "GASOLINE_PREMIUM_GRADE", PriceCondition: "STANDARD", DisplayNote: "Diferença em relação à referência para revisão operacional"})
		}
		got, err := fitPriceExamples(overview)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(map[string]any{"overview": got, "data_mode": "SYNTHETIC"})
		if err != nil {
			t.Fatal(err)
		}
		last := got.Values[len(got.Values)-1]
		if len(body) > panelLimit || last.ApprovedCount != 1234 || last.ExcludedCount != 1111 || last.NegativeCentavos != price.NegativeCentavos || last.PositiveCentavos != price.PositiveCentavos {
			t.Fatalf("comparison %t: %d bytes, %d examples, value %+v", compare, len(body), len(got.PriceComparisons), last)
		}
	}
}
