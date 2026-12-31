package charging

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanTariff struct {
	Currency, Condition, Tax string
	Qualifier                *string
	Start                    int64
	Until                    *int64
	Complete                 bool
	FinalRounding            bool `json:"final_rounding"`
	Minimum, Maximum         *int64
	Components               []struct {
		Dimension string
		Num, Den  int64
		Step      int64
		Grace     int64
	}
}

func leanMoment(second int64) time.Time { return time.Unix(1_800_000_000+second, 0).UTC() }

func (l leanTariff) tariff() Tariff {
	rounding := "FINAL_HALF_UP_CENTAVO"
	if !l.FinalRounding {
		rounding = "SOURCE_SPECIFIC_UNSUPPORTED"
	}
	tariff := Tariff{
		Version: TariffVersion, ID: "11111111-1111-4111-8111-111111111111", Revision: "1", TargetKind: "LOCATION",
		TargetID: "22222222-2222-4222-8222-222222222222", Currency: l.Currency, Condition: l.Condition,
		QualifierID: l.Qualifier, Timezone: "America/Sao_Paulo", ValidFrom: leanMoment(l.Start), TaxBasis: l.Tax,
		MandatoryComponentsComplete: l.Complete, MinimumCentavos: l.Minimum, MaximumCentavos: l.Maximum,
		BillingRounding: rounding, Provenance: "USER_ESTIMATE",
	}
	if l.Until != nil {
		until := leanMoment(*l.Until)
		tariff.ValidUntil = &until
	}
	for _, c := range l.Components {
		tariff.Components = append(tariff.Components, TariffComponent{
			Dimension: c.Dimension, BillingStep: c.Step, GraceSeconds: c.Grace,
			RateCentavos: Rational{Numerator: strconv.FormatInt(c.Num, 10), Denominator: strconv.FormatInt(c.Den, 10)},
		})
	}
	return tariff
}

func TestLeanVehiclesChargeTariff(t *testing.T) {
	type in struct {
		Tariff   leanTariff
		Scenario struct {
			Condition                                string
			Qualifier                                *string
			Start, End                               int64
			Energy, Charging, Idle, Session, Parking *int64
		}
	}
	type out struct {
		State, Reason string
		Cents         *int64
	}
	leancontract.Replay(t, "vehicles/charge-tariff", func(c in) out {
		s := c.Scenario
		estimate, err := Calculate(c.Tariff.tariff(), Scenario{
			Condition: s.Condition, QualifierID: s.Qualifier, WindowStart: leanMoment(s.Start), WindowEnd: leanMoment(s.End),
			EnergyWh: s.Energy, ChargingSeconds: s.Charging, IdleSeconds: s.Idle,
			SessionCount: s.Session, ParkingSeconds: s.Parking,
		})
		var refused *ValidationError
		if errors.As(err, &refused) {
			return out{State: "REFUSED", Reason: refused.Code}
		}
		if estimate.Value == nil {
			return out{State: estimate.State, Reason: estimate.Reason}
		}
		cents, err := strconv.ParseInt(estimate.Value.Numerator, 10, 64)
		if err != nil || estimate.Value.Denominator != "1" || estimate.Unit != "CENTAVOS" {
			t.Fatalf("%+v is not a whole number of centavos", estimate)
		}
		return out{State: estimate.State, Reason: estimate.Reason, Cents: &cents}
	})
}

func TestLeanVehiclesChargeCoverage(t *testing.T) {
	type in struct{ Before, After int64 }
	leancontract.Replay(t, "vehicles/charge-coverage", func(c in) bool {
		next := map[string]int64{"MT": c.After}
		if c.After == 0 {
			next = map[string]int64{"SP": 5}
		}
		drops, err := CoverageDrops(map[string]int64{"MT": c.Before, "UNASSIGNED": 5}, next)
		if err != nil {
			t.Fatal(err)
		}
		return len(drops) == 1 && drops[0] == CoverageDrop{UF: "MT", Previous: c.Before, Next: c.After}
	})
}
