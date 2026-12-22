package domain

const (
	baselineSpans    = 6
	minBaselineSpans = 3
)

// ConsumptionOutlier is one closed span that leaves the pattern of the spans
// before it. Usage is metres, or seconds for an hour meter.
type ConsumptionOutlier struct {
	Signal                      FindingSignal
	ClosedBy, AssetID, Product  string
	HourMeter                   bool
	Usage, Quantity             int64
	BaselineUsage, BaselineFuel int64
	BaselineSpans               int
}

// ConsumptionOutliers compares each closed span with up to six spans before it
// of the same asset, product and meter kind, and with at least three
// (BR-KPI-016, FT-004). Without that baseline nothing is raised.
func ConsumptionOutliers(spans []RatioInterval, thresholdPct int) []ConsumptionOutlier {
	type key struct {
		asset, product string
		hours          bool
	}
	var out []ConsumptionOutlier
	earlier := map[key][]RatioInterval{}
	for _, span := range spans {
		k := key{span.AssetID, span.Product, span.HourSeconds > 0}
		usage := func(v RatioInterval) int64 {
			if k.hours {
				return v.HourSeconds
			}
			return v.DistanceM
		}
		before := earlier[k]
		if len(before) >= minBaselineSpans {
			var distance, fuel int64
			for _, v := range before {
				distance += usage(v)
				fuel += v.QuantityMilli
			}
			if signal := EvaluateFT004ConsumptionOutlier(distance, fuel, usage(span), span.QuantityMilli, thresholdPct); signal.Raised {
				out = append(out, ConsumptionOutlier{Signal: signal, ClosedBy: span.ClosedBy, AssetID: span.AssetID, Product: span.Product, HourMeter: k.hours,
					Usage: usage(span), Quantity: span.QuantityMilli, BaselineUsage: distance, BaselineFuel: fuel, BaselineSpans: len(before)})
			}
		}
		if before = append(before, span); len(before) > baselineSpans {
			before = before[1:]
		}
		earlier[k] = before
	}
	return out
}
