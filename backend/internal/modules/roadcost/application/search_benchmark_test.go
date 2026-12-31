package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

// BenchmarkTripMiss excludes snapshot decoding and warm cache hits. Warm each
// slot once so that the measurement is the steady-state cost per new route.
func BenchmarkTripMiss(b *testing.B) {
	s, err := New(snapshot.Files)
	if err != nil {
		b.Fatal(err)
	}
	for _, q := range []struct {
		name, from, to string
		avoid          bool
	}{
		{"SP_Guarulhos", "3550308", "3518800", false},
		{"SP_Rio", "3550308", "3304557", false},
		{"SP_Rio_no_tolls", "3550308", "3304557", true},
		{"SP_Recife", "3550308", "2611606", false},
	} {
		b.Run(q.name, func(b *testing.B) {
			key := pathKey{q.from, q.to, q.avoid}
			var want Trip
			for range parallelPaths {
				if e := s.paths.paths[key]; e != nil {
					s.paths.recent.Remove(e)
					delete(s.paths.paths, key)
				}
				var err error
				want, err = s.Trip(b.Context(), q.from, q.to, q.avoid)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				if e := s.paths.paths[key]; e != nil {
					s.paths.recent.Remove(e)
					delete(s.paths.paths, key)
				}
				got, err := s.Trip(b.Context(), q.from, q.to, q.avoid)
				if err != nil || got.Path.DistanceMeters != want.Path.DistanceMeters || len(got.Tolls) != len(want.Tolls) {
					b.Fatalf("changed trip: %v", err)
				}
			}
		})
	}
}
