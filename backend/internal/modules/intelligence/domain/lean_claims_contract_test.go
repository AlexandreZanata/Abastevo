package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/ClaimsFinding.lean.

// BR-FIND-001: these are the exact words that a person reads.
func TestLeanClaimsFindingWords(t *testing.T) {
	type in struct {
		Type    FindingType
		Numbers []int64
		Flags   []bool
	}
	type out struct{ Title, Note string }
	leancontract.Replay(t, "claims/finding-words", func(c in) out {
		n := c.Numbers
		evaluate := map[FindingType]func() FindingSignal{
			FindingDuplicateFueling: func() FindingSignal { return EvaluateFT001Duplicate(int(n[0]), int(n[1]), c.Flags[0]) },
			FindingIncoherentReading: func() FindingSignal {
				return EvaluateFT002IncoherentMeter(c.Flags[0], n[0], n[1], int(n[2]), c.Flags[1])
			},
			FindingTankOverCapacity: func() FindingSignal { return EvaluateFT003TankCapacity(n[0], n[1], int(n[2]), c.Flags[0]) },
			FindingConsumptionOutlier: func() FindingSignal {
				return EvaluateFT004ConsumptionOutlier(n[0], n[1], n[2], n[3], int(n[4]))
			},
			FindingDocumentDivergent:   func() FindingSignal { return EvaluateFT005DocDivergence(n[0], n[1], c.Flags[0]) },
			FindingPriceAboveReference: func() FindingSignal { return EvaluateFT006PriceAboveRef(n[0], n[1], n[2], int(n[3]), n[4]) },
		}
		if len(evaluate) != len(FindingTypes()) {
			t.Fatal("a type of the catalogue has no words in the model")
		}
		got := evaluate[c.Type]()
		return out{Title: got.Title, Note: got.NonProof}
	})
}

// BR-KPI-016: the baseline of the consumption detector.
func TestLeanClaimsConsumptionOutliers(t *testing.T) {
	type span struct {
		ID, Asset, Product        string
		Metres, Seconds, Quantity int64
	}
	type in struct {
		Threshold int
		Spans     []span
	}
	type out struct {
		ClosedBy, Severity string
		Usage, Quantity    int64
		Spans              int
	}
	leancontract.Replay(t, "claims/consumption-outliers", func(c in) []out {
		intervals := make([]RatioInterval, 0, len(c.Spans))
		for _, s := range c.Spans {
			intervals = append(intervals, RatioInterval{ClosedBy: s.ID, AssetID: s.Asset, Product: s.Product, DistanceM: s.Metres,
				HourSeconds: s.Seconds, QuantityMilli: s.Quantity})
		}
		got := []out{}
		for _, o := range ConsumptionOutliers(intervals, c.Threshold, DefaultMinSample) {
			if !o.Signal.Raised || o.Signal.Type != FindingConsumptionOutlier {
				t.Errorf("%+v: not a finding of consumption: %+v", c, o)
			}
			for _, s := range c.Spans {
				if s.ID == o.ClosedBy && (o.AssetID != s.Asset || o.Product != s.Product || o.HourMeter != (s.Seconds > 0) || o.Quantity != s.Quantity) {
					t.Errorf("%+v: the finding names another interval: %+v", c, o)
				}
			}
			got = append(got, out{ClosedBy: o.ClosedBy, Severity: string(o.Signal.Severity), Usage: o.BaselineUsage,
				Quantity: o.BaselineFuel, Spans: o.BaselineSpans})
		}
		return got
	})
}
