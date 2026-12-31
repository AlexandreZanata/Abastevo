package metrics

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanVehiclesEnergyPerKm(t *testing.T) {
	type in struct {
		Wh, Cents, Metres             int64
		HasEnergy                     bool `json:"has_energy"`
		Complete, Gap, Segment, Mixed bool
		NoOdometer                    bool `json:"no_odometer"`
		SocWrong                      bool `json:"soc_wrong"`
	}
	type out struct {
		Unknown    string
		WhPerKm    string `json:"wh_per_km"`
		CentsPerKm string `json:"cents_per_km"`
	}
	leancontract.Replay(t, "vehicles/energy-per-km", func(c in) out {
		got := EnergyInterval{
			PurchasedWh: c.Wh, CostCentavos: c.Cents, DistanceMetres: c.Metres, HasEnergy: c.HasEnergy, Complete: c.Complete,
			HasGap: c.Gap, CrossesSegment: c.Segment, OdometerMissing: c.NoOdometer, SocInconsistent: c.SocWrong,
			MixedCarrier: c.Mixed,
		}.Compute()
		return out{got.Unknown, got.WhPerKm, got.CentavosPerKm}
	})
}

func TestLeanVehiclesCombinedCost(t *testing.T) {
	type in struct{ Fuel, Charge, Metres int64 }
	type out struct {
		Unknown string
		Total   int64
		PerKm   string `json:"per_km"`
	}
	leancontract.Replay(t, "vehicles/combined-cost", func(c in) out {
		got := CombinedCostPerKm(c.Fuel, c.Charge, c.Metres)
		return out{got.Unknown, got.TotalCentavos, got.CentavosPerKm}
	})
}

// The three answers are the reason of an unknown, the metres for each
// thousandth of a litre and the centavos for each kilometre, as fractions.
func TestLeanVehiclesPartialFills(t *testing.T) {
	type fill struct {
		Milli, Cost int64
		Full        bool
		Fuel, Unit  string
	}
	type in struct {
		First               fill
		Fills               []fill
		Distance            int64
		Gap, Reset, Missing bool
	}
	of := func(f fill) Fill {
		return Fill{QuantityMilli: f.Milli, TotalCentavos: f.Cost, Full: f.Full, Fuel: f.Fuel, Unit: f.Unit}
	}
	leancontract.Replay(t, "vehicles/partial-fills", func(c in) [3]string {
		interval := Interval{
			StartingFillExcluded: of(c.First), DistanceMetres: c.Distance,
			HasGap: c.Gap, CrossesSegment: c.Reset, OdometerMissing: c.Missing,
		}
		for _, f := range c.Fills {
			interval.Fills = append(interval.Fills, of(f))
		}
		got, err := interval.Compute()
		if err != nil {
			t.Errorf("%+v: %v", c, err)
		}
		return [3]string{got.Unknown, got.KmPerUnit, got.CentavosPerKm}
	})
}
