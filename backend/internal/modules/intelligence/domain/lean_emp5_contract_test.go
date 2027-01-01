package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Insight.lean.

func TestLeanEmp5FindingSettings(t *testing.T) {
	leancontract.Replay(t, "emp5/finding-settings", func(v []int64) bool {
		settings := FindingSettings{DuplicateWindowMinutes: int(v[0]), MaxSpeedKmh: int(v[1]),
			TankTolerancePercent: int(v[2]), OutlierThresholdPercent: int(v[3]),
			DocQtyTolerancePercent: int(v[4]), DocDateToleranceDays: int(v[5]), PriceThresholdPercent: int(v[6]),
			PriceMinDiffCents: v[7], LateEntryDays: int(v[8])}
		err := settings.Validate()
		if err != nil && !errors.Is(err, ErrThresholdOutOfRange) {
			t.Fatal(err)
		}
		return err == nil
	})
}

func TestLeanEmp5FindingSignal(t *testing.T) {
	type in struct {
		Type    FindingType
		Numbers []int64
		Flags   []bool
	}
	leancontract.Replay(t, "emp5/finding-signal", func(c in) string {
		var got FindingSignal
		n := c.Numbers
		switch c.Type {
		case FindingDuplicateFueling:
			got = EvaluateFT001Duplicate(int(n[0]), int(n[1]), c.Flags[0])
		case FindingIncoherentReading:
			got = EvaluateFT002IncoherentMeter(c.Flags[0], n[0], n[1], int(n[2]), c.Flags[1])
		case FindingTankOverCapacity:
			got = EvaluateFT003TankCapacity(n[0], n[1], int(n[2]), c.Flags[0])
		case FindingConsumptionOutlier:
			got = EvaluateFT004ConsumptionOutlier(n[0], n[1], n[2], n[3], int(n[4]))
		case FindingDocumentDivergent:
			got = EvaluateFT005DocDivergence(n[0], n[1], c.Flags[0])
		case FindingPriceAboveReference:
			got = EvaluateFT006PriceAboveRef(n[0], n[1], n[2], int(n[3]), n[4])
		}
		if !got.Raised {
			if got != (FindingSignal{}) {
				t.Errorf("%+v: nothing was raised but the answer is %+v", c, got)
			}
			return "NONE"
		}
		// Every signal says what it does not prove.
		if got.Type != c.Type || got.Title == "" || got.NonProof == "" {
			t.Errorf("%+v: incomplete signal %+v", c, got)
		}
		return string(got.Severity)
	})
}

func TestLeanEmp5FindingDecision(t *testing.T) {
	type in struct {
		State         FindingState
		Author, Actor int
		Reasoned      bool
	}
	person := func(n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprint("member-", n)
	}
	leancontract.Replay(t, "emp5/finding-decision", func(c in) string {
		reason := " \t"
		if c.Reasoned {
			reason = "Checked with the driver"
		}
		err := ValidateFindingDecision(c.State, person(c.Author), person(c.Actor), reason)
		switch {
		case err == nil:
			return ""
		case errors.Is(err, ErrFindingClosed):
			return "FINDING_CLOSED"
		case errors.Is(err, ErrFindingSelfApproval):
			return "SELF_APPROVAL"
		case errors.Is(err, ErrJustificationMissing):
			return "REASON"
		}
		return err.Error()
	})
}
