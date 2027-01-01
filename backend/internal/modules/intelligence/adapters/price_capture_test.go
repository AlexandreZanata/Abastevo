package adapters

import (
	"testing"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

func TestCaptureKeepsAgeCoverageAndUnknownConditionsSeparate(t *testing.T) {
	base := q.CapturePriceCandidatesRow{Product: "DIESEL_S10", Unit: "L", PriceCondition: "STANDARD",
		StationID: "station", Source: "OFFICIAL", Price: 6090, Terms: "STANDARD", PlaceRule: "SAME_MUNICIPALITY", Coverage: 3, Age: 14}
	for _, c := range []struct {
		name   string
		change func(*q.CapturePriceCandidatesRow)
		reason intel.InsufficiencyReason
	}{
		{"last day", func(*q.CapturePriceCandidatesRow) {}, ""},
		{"one day too old", func(r *q.CapturePriceCandidatesRow) { r.Age = 15 }, intel.ReasonReferenceStale},
		{"municipal sample", func(r *q.CapturePriceCandidatesRow) { r.Coverage = 2 }, intel.ReasonLowCoverage},
		{"matching station", func(r *q.CapturePriceCandidatesRow) { r.PlaceRule = "SAME_STATION"; r.Coverage = 1 }, ""},
		{"expired community", func(r *q.CapturePriceCandidatesRow) { r.Source = "COMMUNITY"; r.Age = 1 }, intel.ReasonReferenceStale},
		{"unnamed promotion", func(r *q.CapturePriceCandidatesRow) { r.Terms = "APP"; r.PriceCondition = "APP" }, intel.ReasonConditionUnknown},
		{"free text", func(r *q.CapturePriceCandidatesRow) { r.Terms = "cash with conditions" }, intel.ReasonConditionUnknown},
		{"different conditions", func(r *q.CapturePriceCandidatesRow) { r.Terms = "CREDIT" }, intel.ReasonConditionMismatch},
	} {
		r := base
		c.change(&r)
		v := evaluateCapture(r, 150000, 97350)
		if v.Reason != c.reason || (v.Status == "COMPUTED") != (c.reason == "") || (c.reason == "" && v.Difference != 6000) || (c.reason != "" && v.Difference != 0) {
			t.Error(c.name, v.Status, v.Reason)
		}
	}
}
