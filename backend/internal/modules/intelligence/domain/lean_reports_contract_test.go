package domain

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/ReportsFigures.lean.

func TestLeanReportsOperatingRate(t *testing.T) {
	type in struct {
		Cents, Usage int64
		Meter        string
	}
	type out struct {
		Value  int64
		Reason InsufficiencyReason
	}
	leancontract.Replay(t, "reports/operating-rate", func(c in) out {
		text, reason := OperatingRate(c.Cents, c.Usage, c.Meter == "HOUR_METER")
		if (text == "") != (reason != "") {
			t.Errorf("%+v: %q with the reason %q", c, text, reason)
		}
		value, _ := strconv.ParseInt(text, 10, 64)
		return out{value, reason}
	})
}

type leanPercent struct {
	Shown  string
	Reason InsufficiencyReason
}

func TestLeanReportsAvailability(t *testing.T) {
	type in struct{ Active, Lost int64 }
	leancontract.Replay(t, "reports/availability", func(c in) leanPercent {
		got := ComputeAvailability(c.Active, c.Lost)
		if (got.Status == "COMPUTED") != (got.Reason == "") || got.AvailableSeconds+got.UnavailableSeconds != got.ActiveSeconds {
			t.Errorf("%+v: %+v", c, got)
		}
		return leanPercent{got.Percent1DP, got.Reason}
	})
}

func TestLeanReportsVariation(t *testing.T) {
	type in struct {
		BaseNum, CurNum, BaseDen, CurDen int64
		SameMethod                       bool
	}
	leancontract.Replay(t, "reports/variation", func(c in) leanPercent {
		current := KPIVersion
		if !c.SameMethod {
			current = "kpi-v2"
		}
		got := ComputeVariation(c.BaseNum, c.CurNum, c.BaseDen, c.CurDen, KPIVersion, current)
		if (got.Status == "COMPUTED") != (got.Reason == "") {
			t.Errorf("%+v: %+v", c, got)
		}
		return leanPercent{got.Percent1DP, got.Reason}
	})
}

// BR-TRUTH-005: a finding says what differs and asks for a review. No model:
// the rule is about words, so every text of the catalogue is read here.
func TestReportsFindingWordsAskForAReview(t *testing.T) {
	signals := []FindingSignal{
		EvaluateFT001Duplicate(1, 30, false), EvaluateFT001Duplicate(1, 30, true),
		EvaluateFT002IncoherentMeter(true, 0, 0, 150, false), EvaluateFT002IncoherentMeter(false, 200_000, 3600, 150, false),
		EvaluateFT002IncoherentMeter(false, 0, 0, 150, true),
		EvaluateFT003TankCapacity(1, 1, 0, true), EvaluateFT003TankCapacity(110, 100, 0, false), EvaluateFT003TankCapacity(130, 100, 0, false),
		EvaluateFT004ConsumptionOutlier(100, 10, 130, 10, 20), EvaluateFT004ConsumptionOutlier(100, 10, 200, 10, 20),
		EvaluateFT005DocDivergence(1000, 1010, false), EvaluateFT005DocDivergence(1000, 1000, true),
		EvaluateFT006PriceAboveRef(106, 100, 1000, 5, 0), EvaluateFT006PriceAboveRef(115, 100, 1000, 5, 0),
		EvaluateFT006PriceAboveRef(130, 100, 1000, 5, 0),
	}
	accusations := []string{"fraud", "desvi", "furt", "roub", "adulter", "irregular", "culp", "perda", "perdeu", "prejuízo", "economi",
		"sobrepreço", "indevid", "ilegal"}
	seen := []FindingType{}
	for i, s := range signals {
		if !s.Raised || s.Title == "" {
			t.Fatalf("signal %d was not raised with a title: %+v", i, s)
		}
		seen = append(seen, s.Type)
		for _, word := range accusations {
			if strings.Contains(strings.ToLower(s.Title), word) {
				t.Errorf("%s accuses with %q: %s", s.Type, word, s.Title)
			}
		}
		if !strings.HasPrefix(s.NonProof, "Não comprova ") && !strings.HasPrefix(s.NonProof, "Não avalia ") {
			t.Errorf("%s does not say what it does not prove: %q", s.Type, s.NonProof)
		}
	}
	for _, known := range FindingTypes() {
		if !slices.Contains(seen, known) {
			t.Errorf("no text of %s was read", known)
		}
	}
}
