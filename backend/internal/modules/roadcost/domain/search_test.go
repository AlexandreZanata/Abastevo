package domain

import (
	"reflect"
	"testing"
)

// B-BR-ROAD-03. A previous search cannot open a one-way road, carry a toll
// into a detour or change any road or toll in a path already returned.
func TestSearchResetsAfterEachTrip(t *testing.T) {
	g := testGraph(t)
	from, _ := g.City("3550308")
	to, _ := g.City("4106902")
	search := g.NewSearch()
	saved, ok := search.Path(from, to, false)
	if !ok {
		t.Fatal("missing direct route")
	}
	for _, q := range []struct {
		from, to City
		avoid    bool
	}{
		{to, from, false}, {from, to, true}, {from, from, false}, {from, to, false},
	} {
		got, ok := search.Path(q.from, q.to, q.avoid)
		want, exists := g.Path(q.from, q.to, q.avoid)
		if ok != exists || !reflect.DeepEqual(got, want) {
			t.Fatalf("reused search returned %v (%t), fresh search returned %v (%t)", got, ok, want, exists)
		}
	}
	want, _ := g.Path(from, to, false)
	if !reflect.DeepEqual(saved, want) {
		t.Fatal("a later search changed an earlier result")
	}
}
