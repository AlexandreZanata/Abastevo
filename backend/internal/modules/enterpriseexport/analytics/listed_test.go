package analytics

import (
	"reflect"
	"slices"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// A delisted station (B-BR-D13) counts for no figure and has no position: the
// projection is the one of a sheet without its prices, and says how many
// observations it left out.
func TestDelistedStationsLeaveTheFigures(t *testing.T) {
	for _, status := range []string{"suspended", "revoked"} {
		in := fixtureInput()
		in.Stations[1].OperationStatus = status
		got, err := Compute(in, Options{})
		if err != nil {
			t.Fatal(err)
		}
		without := fixtureInput()
		without.Stations = slices.Delete(without.Stations, 1, 2)
		without.Prices = slices.DeleteFunc(without.Prices, func(price enterpriseexport.Price) bool { return price.StationID == stationB })
		want, err := Compute(without, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Summaries, want.Summaries) || !reflect.DeepEqual(got.Rankings, want.Rankings) {
			t.Errorf("%s: the station is still in the figures", status)
		}
		coverage, expected := findCoverage(t, got, rev1), findCoverage(t, want, rev1)
		if coverage.Excluded["delisted_station"] != 1 {
			t.Errorf("%s: excluded = %v", status, coverage.Excluded)
		}
		if coverage.SourceObservations != expected.SourceObservations+1 || coverage.IncludedObservations != expected.IncludedObservations ||
			coverage.StationCount != 3 || coverage.DirectoryStations != 3 || coverage.UnpricedStations != 0 {
			t.Errorf("%s: coverage = %+v", status, coverage)
		}
	}
	// A status that no rule describes hides nothing.
	in := fixtureInput()
	in.Stations[1].OperationStatus = "in review"
	projection, err := Compute(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rank := findRanking(t, projection, rev1, "GASOLINE_REGULAR", "L", LevelNational, "BR"); rank.PopulationStations != 4 {
		t.Errorf("unknown status: ranking = %+v", rank)
	}
}
