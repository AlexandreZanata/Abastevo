package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestCityWeeksCountEachStationOnce(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	at := func(city, station, product string, amount int64, on time.Time, row int) CityObservation {
		return CityObservation{MunicipalityCode: city, Station: station, Product: product, Unit: "L", AmountMilli: amount, CollectedOn: on, SourceRow: row}
	}
	got := CityWeeks([]CityObservation{
		at("5107602", "a", "ETHANOL", 4000, day(14), 10),
		at("5107602", "a", "ETHANOL", 4200, day(16), 11), // newer collection of the same station
		at("5107602", "b", "ETHANOL", 4600, day(15), 13),
		at("5107602", "b", "ETHANOL", 9999, day(15), 14), // same day: the first row stands
		at("5107602", "b", "GASOLINE_REGULAR", 6000, day(15), 15),
		at("1100122", "c", "ETHANOL", 5000, day(15), 16),
	})
	want := []CityWeek{
		{"1100122", "ETHANOL", "L", 1, 1, 5000, 5000, 5000},
		{"5107602", "ETHANOL", "L", 2, 4, 8800, 4200, 4600},
		{"5107602", "GASOLINE_REGULAR", "L", 1, 1, 6000, 6000, 6000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if out := CityWeeks(nil); len(out) != 0 {
		t.Errorf("no rows gave %+v", out)
	}
}

func TestReviewCountsTheRowsOfUnlistedSellers(t *testing.T) {
	for name, tc := range map[string]struct {
		staged, unlisted, quarantined int64
		want                          string
	}{
		"mostly unlisted, few refused": {10, 985, 5, ""},
		"no seller is known":           {0, 100, 0, "empty"},
		"no seller is known, one bad":  {0, 100, 1, "empty"},
		"nothing at all":               {0, 0, 0, "empty"},
		"all refused":                  {0, 0, 9, "quarantine-share"},
		"too many refused":             {10, 10, 20, "quarantine-share"},
	} {
		if got := ReviewSheet(tc.staged, tc.unlisted, tc.quarantined, 0, false); got.Reason != tc.want || got.Publish != (tc.want == "") {
			t.Errorf("%s = %+v, want %q", name, got, tc.want)
		}
	}
	// A listed week still answers for a sudden drop.
	if got := ReviewSheet(70, 900, 0, 100, true); got.Reason != "row-drop" {
		t.Errorf("drop = %+v", got)
	}
}

func TestCitySellersCountsEachSellerOnce(t *testing.T) {
	got := CitySellers([]CityObservation{
		{MunicipalityCode: "5107602", Station: "a", Product: "ETHANOL"},
		{MunicipalityCode: "5107602", Station: "a", Product: "GASOLINE_REGULAR"},
		{MunicipalityCode: "5107602", Station: "b", Product: "ETHANOL"},
		{MunicipalityCode: "1100122", Station: "a", Product: "ETHANOL"},
	})
	if want := map[string]int{"5107602": 2, "1100122": 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("sellers = %v, want %v", got, want)
	}
}
