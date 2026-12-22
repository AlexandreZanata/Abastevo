package domain

import "testing"

func cents(value int64) *int64 { return &value }

func TestVehicleClassesChargeTheRightBase(t *testing.T) {
	toll := Toll{Car: cents(1_045), Moto: cents(0), Axle: cents(1_100), CarWeekend: cents(1_500)}
	for class, want := range map[string]int64{
		"MOTORCYCLE": 0, "CAR": 1_045, "CAR_TRAILER_3_AXLES": 1_568, "CAR_TRAILER_4_AXLES": 2_090,
		"COMMERCIAL_2": 2_200, "COMMERCIAL_9": 9_900,
	} {
		parsed, ok := ParseVehicleClass(class)
		if !ok || parsed.String() != class {
			t.Fatalf("%s was refused", class)
		}
		if got, ok := parsed.Charge(toll, false); !ok || got != want {
			t.Errorf("%s: got %d, want %d", class, got, want)
		}
	}
	car, _ := ParseVehicleClass("CAR")
	if got, _ := car.Charge(toll, true); got != 1_500 {
		t.Errorf("weekend car: %d", got)
	}
	truck, _ := ParseVehicleClass("COMMERCIAL_2")
	if got, _ := truck.Charge(toll, true); got != 2_200 {
		t.Errorf("a missing weekend price keeps the regular one: %d", got)
	}
	for _, class := range []string{"", "BUS", "COMMERCIAL_1", "COMMERCIAL_10", "COMMERCIAL_x"} {
		if _, ok := ParseVehicleClass(class); ok {
			t.Errorf("%q was accepted", class)
		}
	}
}

func TestTotalsNeverHideAMissingPrice(t *testing.T) {
	car, _ := ParseVehicleClass("CAR")
	got := SumTolls([]Toll{
		{Car: cents(500), PriceStatus: StatusOfficial},
		{Car: cents(300), PriceStatus: StatusUnconfirmed},
		{PriceStatus: StatusUnknown},
		{Car: cents(900), ByDistance: true, PriceStatus: StatusUnknown},
	}, car, false)
	if want := (TollTotals{Amount: 800, Priced: 2, Unknown: 1, Unconfirmed: 1, ByDistance: 1}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
