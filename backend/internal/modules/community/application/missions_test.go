package application

import (
	"math"
	"testing"
)

const missionStation = "d6c74c23-63db-4c24-a2e5-408cb23bad26"

func TestValidateCity_COIN21(t *testing.T) {
	if city, err := ValidateCity("MT", "5103403"); err != nil || city != (City{"MT", "5103403"}) {
		t.Fatalf("%+v %v", city, err)
	}
	for _, bad := range [][2]string{{"", ""}, {"MT", ""}, {"", "5103403"}, {"XX", "5103403"}, {"mt", "5103403"}, {"MT", "510340"}, {"MT", "51034033"}, {"MT", "51034a3"}} {
		if _, err := ValidateCity(bad[0], bad[1]); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidateMissions_COIN22(t *testing.T) {
	if f, err := ValidateNearbyMissions(-15.6, -56.1, 3000, 20, NearbyMissionKey(812.5, missionStation)); err != nil || f.AfterDistance != 812.5 || f.AfterID != missionStation {
		t.Fatalf("%+v %v", f, err)
	}
	for name, bad := range map[string]struct {
		lat, lon      float64
		radius, limit int
		key           string
	}{
		"latitude":          {91, 0, 3000, 20, ""},
		"longitude":         {0, -181, 3000, 20, ""},
		"not a number":      {math.NaN(), 0, 3000, 20, ""},
		"infinite":          {0, math.Inf(1), 3000, 20, ""},
		"small radius":      {0, 0, 99, 20, ""},
		"large radius":      {0, 0, 15001, 20, ""},
		"no rows":           {0, 0, 3000, 0, ""},
		"too many rows":     {0, 0, 3000, 51, ""},
		"key":               {0, 0, 3000, 20, "x"},
		"negative distance": {0, 0, 3000, 20, "-1:" + missionStation},
		"distance NaN":      {0, 0, 3000, 20, "NaN:" + missionStation},
		"key station":       {0, 0, 3000, 20, "1:x"},
	} {
		if _, err := ValidateNearbyMissions(bad.lat, bad.lon, bad.radius, bad.limit, bad.key); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	city := City{"MT", "5103403"}
	if f, err := ValidateCityMissions(city, 50, missionStation); err != nil || f.AfterID != missionStation {
		t.Fatalf("%+v %v", f, err)
	}
	for _, bad := range []struct {
		limit int
		key   string
	}{{0, ""}, {51, ""}, {20, "x"}} {
		if _, err := ValidateCityMissions(city, bad.limit, bad.key); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
