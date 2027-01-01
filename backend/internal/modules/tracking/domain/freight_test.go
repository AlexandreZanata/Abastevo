package domain

import "testing"

func TestFreightPlanRejectsBlockedLegKeepsUnknownAndDistinctStops(t *testing.T) {
	vehicle := Truck{HeightMM: 3800, GrossKG: 18000, Cargo: "HAZARDOUS"}
	yes, no := true, false
	restriction := RoadLimit{Source: "Synthetic signed survey", VerifiedDay: "2026-01-02", MaxHeightMM: 3700, MaxWeightKG: 20000, CargoAllowed: &yes}
	if AssessLeg(&vehicle, &restriction) != "BLOCKED" {
		t.Fatal("low bridge")
	}
	restriction.MaxHeightMM = 4000
	restriction.MaxWeightKG = 17000
	if AssessLeg(&vehicle, &restriction) != "BLOCKED" {
		t.Fatal("weight")
	}
	restriction.MaxWeightKG = 20000
	restriction.CargoAllowed = &no
	if AssessLeg(&vehicle, &restriction) != "BLOCKED" {
		t.Fatal("cargo")
	}
	restriction.CargoAllowed = nil
	if AssessLeg(&vehicle, &restriction) != "INCOMPLETE" || AssessLeg(&vehicle, nil) != "INCOMPLETE" {
		t.Fatal("missing data")
	}
	restriction.CargoAllowed = &yes
	if AssessLeg(&vehicle, &restriction) != "WITHIN_RECORDED_LIMITS" {
		t.Fatal("complete")
	}
	d := Delivery{Reference: "A", WindowStart: "2027-02-01T09:00:00-03:00", WindowEnd: "2027-02-01T10:00:00-03:00", ServiceMinutes: 15, TravelMinutes: 40}
	other := d
	other.Reference = "B"
	pts := []RouteWaypoint{{Label: "Origin", Source: WaypointCoordinates, Lat: 1, Lon: 1, Truck: &vehicle},
		{Label: "Unload", Source: WaypointCoordinates, Lat: 2, Lon: 2, Delivery: &d, Restriction: &restriction},
		{Label: "Unload", Source: WaypointCoordinates, Lat: 2, Lon: 2, Delivery: &other}}
	validate := func() error {
		_, err := ValidateRoutePlanInput(RouteOwnerTrip, "d4f24d9e-b02c-4023-92af-fc03a79a42ed", 1, pts, RouteOptions{}, nil, nil, "")
		return err
	}
	if err := validate(); err != nil {
		t.Fatal(err)
	}
	restriction.CargoAllowed = &no
	if validate() == nil {
		t.Fatal("blocked plan saved")
	}
	restriction.CargoAllowed = &yes
	other.Reference = "A"
	if validate() == nil {
		t.Fatal("duplicate reference")
	}
	other.Reference = "C"
	other.WindowEnd = other.WindowStart
	if validate() == nil {
		t.Fatal("empty window")
	}
}
