package metrics

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanFill struct {
	Milli, Cost int64
	Full        bool
	Fuel, Unit  string
}

func (f leanFill) fill() Fill {
	return Fill{QuantityMilli: f.Milli, TotalCentavos: f.Cost, Full: f.Full, Fuel: f.Fuel, Unit: f.Unit}
}

type leanInterval struct {
	First               leanFill
	Fills               []leanFill
	Distance            int64
	Gap, Reset, Missing bool
}

func (i leanInterval) compute(t *testing.T) Result {
	in := Interval{
		StartingFillExcluded: i.First.fill(), DistanceMetres: i.Distance,
		HasGap: i.Gap, CrossesSegment: i.Reset, OdometerMissing: i.Missing,
	}
	for _, f := range i.Fills {
		in.Fills = append(in.Fills, f.fill())
	}
	got, err := in.Compute()
	if (err != nil) != (got.Unknown == "input-out-of-bounds") {
		t.Errorf("%+v: %+v with the error %v", i, got, err)
	}
	return got
}

// The answers are the reason of an unknown, the metres for each thousandth of
// a litre and the centavos for each kilometre, as fractions.
func TestLeanContractConsumption(t *testing.T) {
	leancontract.Replay(t, "coins/consumption", func(c leanInterval) [3]string {
		got := c.compute(t)
		return [3]string{got.Unknown, got.KmPerUnit, got.CentavosPerKm}
	})
}
