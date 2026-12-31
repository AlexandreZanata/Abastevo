package adapters

import (
	"testing"

	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-741, 742: the lines that the panel shows for each vehicle.
func TestLeanContractEmp7ConsumptionLines(t *testing.T) {
	type in struct {
		Spans []struct {
			Asset, Product         string
			Hours, Imported        bool
			Reason                 intel.InsufficiencyReason
			Usage, Quantity, Cents int64
		}
	}
	type line struct {
		Product                string
		Hours, Imported        bool
		Usage, Quantity, Cents int64
		Spans, Insufficient    int
	}
	leancontract.Replay(t, "emp7/consumption-lines", func(c in) map[string][]line {
		spans := make([]intel.ConsumptionSpan, 0, len(c.Spans))
		for _, s := range c.Spans {
			spans = append(spans, intel.ConsumptionSpan{AssetID: s.Asset, Product: s.Product, HourMeter: s.Hours, Imported: s.Imported, InPeriod: true,
				Reason: s.Reason, Usage: s.Usage, QuantityMilli: s.Quantity, CostCentavos: s.Cents})
		}
		answer := map[string][]line{}
		for asset, totals := range consumptionTotals(spans) {
			for _, v := range totals {
				if v.Basis != "HOURS" && v.Basis != "DISTANCE" {
					t.Errorf("a line has the basis %q", v.Basis)
				}
				answer[asset] = append(answer[asset], line{v.Product, v.Basis == "HOURS", v.Imported, v.Usage, v.QuantityMilli, v.CostCentavos, v.Spans, v.Insufficient})
			}
		}
		return answer
	})
}
