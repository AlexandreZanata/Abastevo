package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanVehiclesTollCharge(t *testing.T) {
	type in struct {
		Class   string
		Toll    Toll
		Weekend bool
	}
	leancontract.Replay(t, "vehicles/toll-charge", func(c in) *int64 {
		class, ok := ParseVehicleClass(c.Class)
		if !ok {
			t.Fatalf("%s was refused", c.Class)
		}
		if amount, ok := class.Charge(c.Toll, c.Weekend); ok {
			return &amount
		}
		return nil
	})
}

func TestLeanVehiclesTollTotals(t *testing.T) {
	type in struct {
		Class   string
		Tolls   []Toll
		Weekend bool
	}
	leancontract.Replay(t, "vehicles/toll-totals", func(c in) TollTotals {
		class, ok := ParseVehicleClass(c.Class)
		if !ok {
			t.Fatalf("%s was refused", c.Class)
		}
		whole := SumTolls(c.Tolls, class, c.Weekend)
		for cut := range c.Tolls {
			if got := SumTolls(c.Tolls[:cut], class, c.Weekend).Plus(SumTolls(c.Tolls[cut:], class, c.Weekend)); got != whole {
				t.Errorf("two ways cut at %d: %+v, together %+v", cut, got, whole)
			}
		}
		return whole
	})
}

func TestLeanVehiclesTripEnergy(t *testing.T) {
	type in struct{ Distance, Tenths, Price int64 }
	type out struct{ Volume, Cost int64 }
	leancontract.Replay(t, "vehicles/trip-energy", func(c in) *out {
		energy, err := TripCostRequest{DistanceMeters: c.Distance, KmLTenths: c.Tenths, PriceMilli: c.Price}.Energy()
		if err != nil {
			return nil
		}
		return &out{energy.VolumeMilli, energy.Cost}
	})
}

func TestLeanVehiclesFreightFloor(t *testing.T) {
	type in struct {
		Columns []struct {
			Axles   int
			CCD, CC int64
		}
		Axles          int
		Distance, Back int64
	}
	type out struct {
		Axles                 int
		Displacement, Loading int64
		EmptyReturn           int64 `json:"empty_return"`
		Floor                 int64
	}
	leancontract.Replay(t, "vehicles/freight-floor", func(c in) *out {
		row := map[int]Coefficients{}
		for _, column := range c.Columns {
			row[column.Axles] = Coefficients{CCDE4: column.CCD, CC: column.CC}
		}
		rows := []CargoRow{{Cargo: "GENERAL", Axles: row}}
		act := FreightFloor{Tables: []FreightTable{{Code: "A", Combination: true, Rows: rows}}}
		rate, err := act.Rate(FreightClass{Axles: c.Axles, Cargo: "GENERAL", Combination: true})
		if err != nil {
			return nil
		}
		quote, err := rate.Quote(c.Distance, c.Back)
		if err != nil {
			return nil
		}
		return &out{quote.AxlesUsed, quote.Displacement, quote.Loading, quote.EmptyReturn, quote.Floor}
	})
}
