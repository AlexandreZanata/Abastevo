package read

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// The expected metres come from ST_Distance on geography (PostGIS 3.6.4).
func TestDistanceIsTheGeodesicOfPostGIS(t *testing.T) {
	for _, c := range []struct{ lat1, lon1, lat2, lon2, want float64 }{
		{-8.681028010977066, -48.276282681063854, -8.689769646964846, -48.23689790948046, 4440.86715914},
		{-28.408851115247288, -67.05916324167467, -28.430058797206886, -67.01852541232469, 4623.59040001},
		{-0.6960465146193471, -41.877394087672315, -0.6755746520863116, -41.847937327215526, 3984.37197082},
		{-23.55, -46.63, -23.55, -46.63, 0},
	} {
		if got := surfaceAt(c.lat1, c.lon1).distanceM(surfaceAt(c.lat2, c.lon2)); math.Abs(got-c.want) > 1.5e-8 {
			t.Errorf("distance %v, PostGIS says %v", got, c.want)
		}
	}
}

func TestNearbyPagesWalkEveryCandidateInOrder(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	origin := application.NearbyFilter{Lat: -23.55, Lon: -46.63, RadiusM: 5000}
	type station struct {
		at surfacePoint
		id [16]byte
	}
	var stations []station
	for range 700 {
		s := station{at: surfaceAt(origin.Lat+rng.Float64()*0.12-0.06, origin.Lon+rng.Float64()*0.12-0.06)}
		if len(stations) > 0 && rng.IntN(4) == 0 {
			s.at = stations[rng.IntN(len(stations))].at // several stations on one spot
		}
		for i := range s.id {
			s.id[i] = byte(rng.IntN(256))
		}
		stations = append(stations, s)
	}
	var want []ranked
	for i, s := range stations {
		if d := surfaceAt(origin.Lat, origin.Lon).distanceM(s.at); d <= 5000 {
			want = append(want, ranked{d, s.id, i})
		}
	}
	slices.SortFunc(want, compareRanked)
	for _, limit := range []int{1, 7, 100} {
		var got []ranked
		for key := ""; ; {
			f, err := application.ValidateNearby(origin.Lat, origin.Lon, origin.RadiusM, limit, key)
			if err != nil {
				t.Fatal(err)
			}
			page, err := newNearbyPage(f)
			if err != nil {
				t.Fatal(err)
			}
			for i, s := range stations {
				page.offer(s.at, s.id, i)
			}
			found, next := page.stations()
			got = append(got, found...)
			if next == "" {
				break
			}
			if len(found) != limit {
				t.Fatalf("a page of %d has %d stations and a next one", limit, len(found))
			}
			key = next
		}
		if !slices.Equal(got, want) {
			t.Fatalf("limit %d: the pages differ from the whole order (%d of %d stations)", limit, len(got), len(want))
		}
	}
}
