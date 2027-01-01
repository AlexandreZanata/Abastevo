package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Rules/VehiclesElectric.lean: what a car of each kind carries to the cloud.
// A car without a tank travels with the capacity zero.
func TestLeanVehiclesEnergyPartsCloud(t *testing.T) {
	type in struct {
		Kind          string
		Tank, Battery bool
	}
	leancontract.Replay(t, "vehicles/energy-parts-cloud", func(c in) bool {
		v := testVehicle()
		v.Propulsion = strPtr(c.Kind)
		if !c.Tank {
			v.CapacityMilli = 0
		}
		if c.Battery {
			v.BatteryWh = intPtr(38000)
		}
		_, err := NormalizeVehicle(v)
		return err == nil
	})
}
