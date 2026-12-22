package domain

import (
	"errors"
	"testing"
)

func TestEnergyUsesOnlyTheTypedValues(t *testing.T) {
	// 408 km at 12.0 km/l and R$ 6,199: 34 litres, R$ 210,77.
	got, err := TripCostRequest{DistanceMeters: 408_000, KmLTenths: 120, PriceMilli: 6_199}.Energy()
	if err != nil || got != (TripEnergy{VolumeMilli: 34_000, Cost: 21_077}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []TripCostRequest{{408_000, 0, 6_199}, {408_000, 120, 0}, {-1, 120, 6_199}, {408_000, 1_001, 1}, {30_000_000, 120, 1}} {
		if _, err := bad.Energy(); !errors.Is(err, ErrInvalidTrip) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
