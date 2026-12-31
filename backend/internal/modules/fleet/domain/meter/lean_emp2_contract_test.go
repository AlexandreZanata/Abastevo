package meter_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Meter.lean. The verdict
// itself is also replayed by TestLeanContractMeterVerdict.
func TestLeanEmp2MeterCheck(t *testing.T) {
	type in struct {
		Kind        meter.Kind
		Limit, Skew int64
		Modulus     *int64
		Series      []leanEntry
		Candidate   leanPoint
	}
	type out struct {
		Refused        bool
		State          meter.State
		Flags          []meter.Flag
		Retroactive    bool
		Previous, Next string
	}
	leancontract.Replay(t, "emp2/meter-check", func(c in) out {
		policy, err := meter.NewPlausibility(c.Limit, c.Skew)
		if err == nil {
			got, wrong := policy.CheckMeter(c.Kind, c.Modulus, leanSeries(c.Series), c.Candidate.point())
			if wrong == nil {
				return out{State: got.State, Flags: append([]meter.Flag{}, got.Flags...), Retroactive: got.Retroactive,
					Previous: got.Previous, Next: got.Next}
			}
			err = wrong
		}
		if !errors.Is(err, meter.ErrInvalid) {
			t.Fatal(err)
		}
		return out{Refused: true}
	})
}
