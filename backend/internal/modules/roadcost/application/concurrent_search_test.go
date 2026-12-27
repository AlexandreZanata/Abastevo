package application

import (
	"reflect"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

func TestConcurrentTripsKeepIndependentRoutes(t *testing.T) {
	public, err := New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	paid := public.WithOwnSlots()
	var wait sync.WaitGroup
	start := make(chan struct{})
	for i, cities := range [][2]string{
		{"3550308", "3304557"}, {"3304557", "3550308"},
		{"3550308", "4106902"}, {"4106902", "3550308"},
	} {
		for _, avoid := range []bool{false, true} {
			service := public
			if i%2 == 1 {
				service = paid
			}
			from, _ := service.graph.City(cities[0])
			to, _ := service.graph.City(cities[1])
			wait.Go(func() {
				<-start
				got, err := service.Trip(t.Context(), cities[0], cities[1], avoid)
				want, ok := service.graph.Path(from, to, avoid)
				if !ok || err != nil || !reflect.DeepEqual(got.Path, want) {
					t.Errorf("changed trip %v, avoid tolls=%t: %v", cities, avoid, err)
				}
			})
		}
	}
	close(start)
	wait.Wait()
}
