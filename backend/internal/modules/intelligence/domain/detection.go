package domain

const (
	baselineSpans = 6
	// DefaultMinSample is how many closed intervals make a full sample while
	// the company does not choose another number (BR-KPI-016).
	DefaultMinSample = 3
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
	// Baseline names the fuelings that closed the spans compared with.
	Baseline []string
}

// ConsumptionOutliers compares each closed span with up to six spans before it
// of the same asset, product and meter kind, and with at least minSample of
// them (BR-KPI-016, FT-004); a larger minimum reaches further back. Without
// that baseline nothing is raised.
func ConsumptionOutliers(spans []RatioInterval, thresholdPct, minSample int) []ConsumptionOutlier {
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
		if len(before) >= minSample {
			var distance, fuel int64
			var closers []string
			for _, v := range before {
				distance += usage(v)
				fuel += v.QuantityMilli
				closers = append(closers, v.ClosedBy)
			}
			if signal := EvaluateFT004ConsumptionOutlier(distance, fuel, usage(span), span.QuantityMilli, thresholdPct); signal.Raised {
				out = append(out, ConsumptionOutlier{Signal: signal, ClosedBy: span.ClosedBy, AssetID: span.AssetID, Product: span.Product, HourMeter: k.hours,
					Usage: usage(span), Quantity: span.QuantityMilli, BaselineUsage: distance, BaselineFuel: fuel, BaselineSpans: len(before), Baseline: closers})
			}
		}
		if before = append(before, span); len(before) > max(baselineSpans, minSample) {
			before = before[1:]
		}
		earlier[k] = before
	}
	return out
}

// SpanFuelings names the fuelings of a span: after the opening one up to the
// closing one, in the order of the events that made it. The places are found
// once, because a company asks about many spans of the same events.
func SpanFuelings(events []FuelMeasurement) func(ConsumptionSpan) []FuelMeasurement {
	place := make(map[string]int, len(events))
	for i, m := range events {
		place[m.ID] = i
	}
	return func(span ConsumptionSpan) []FuelMeasurement {
		from, opened := place[span.OpenedBy]
		to, closed := place[span.ClosedBy]
		if !opened || !closed || to <= from {
			return nil
		}
		return events[from+1 : to+1]
	}
}

// SuspectReadingsInSpans names the fuelings whose suspect reading left a closed
// consumption span without its figure (FT-002).
func SuspectReadingsInSpans(events []FuelMeasurement) map[string]bool {
	broken := map[string]bool{}
	fuelings := SpanFuelings(events)
	for _, hours := range []bool{false, true} {
		spans, _ := ConsumptionSpans(events, hours)
		for _, span := range spans {
			if span.Reason != ReasonReadingSuspect {
				continue
			}
			for _, m := range fuelings(span) {
				if m.problem(hours) == ReasonReadingSuspect {
					broken[m.ID] = true
				}
			}
		}
	}
	return broken
}
