package domain

import (
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

type testEdge struct {
	to, meters, deci, road, uf int
	tolls                      []int
}

func encodeGraph(edges [][]testEdge) []byte {
	out := []byte(graphMagic)
	number := func(value int) { out = binary.AppendUvarint(out, uint64(value)) }
	texts := func(values ...string) {
		number(len(values))
		for _, value := range values {
			number(len(value))
			out = append(out, value...)
		}
	}
	texts("PR", "SP")
	texts("", "BR-116", "SP-330")
	texts("osm-1", "osm-2")
	number(2)
	for _, city := range []struct {
		code       int
		name       string
		uf, vertex int
	}{{3550308, "São Paulo", 1, 0}, {4106902, "Curitiba", 0, 2}} {
		number(city.code)
		number(len(city.name))
		out = append(out, city.name...)
		number(city.uf)
		number(city.vertex)
		number(0)
	}
	number(len(edges))
	for vertex, list := range edges {
		number(len(list))
		for _, e := range list {
			gap := e.to - vertex
			number(int(uint32((gap << 1) ^ (gap >> 31))))
			number(e.meters)
			number(e.deci)
			number(e.road)
			number(e.uf)
			number(len(e.tolls))
			for _, toll := range e.tolls {
				number(toll)
			}
		}
	}
	return out
}

func testGraph(t *testing.T) *Graph {
	t.Helper()
	graph, err := DecodeGraph(encodeGraph([][]testEdge{
		{{1, 200_000, 80_000, 1, 1, []int{0}}, {3, 250_000, 150_000, 2, 1, nil}},
		{{2, 200_000, 80_000, 1, 0, []int{0, 1}}},
		{},
		{{2, 250_000, 150_000, 2, 0, nil}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

func TestPathFollowsTheFastestRoadAndCountsAPlazaOnce(t *testing.T) {
	graph := testGraph(t)
	from, _ := graph.City("3550308")
	to, _ := graph.City("4106902")
	path, ok := graph.Path(from, to, false)
	if !ok || path.DistanceMeters != 400_000 || path.DurationSeconds != 16_000 {
		t.Fatalf("%+v %v", path, ok)
	}
	if !slices.Equal(path.TollIDs, []string{"osm-1", "osm-2"}) || !slices.Equal(path.Roads, []string{"BR-116"}) || !slices.Equal(path.UFs, []string{"SP", "PR"}) {
		t.Fatalf("%+v", path)
	}
	free, ok := graph.Path(from, to, true)
	if !ok || free.DistanceMeters != 500_000 || len(free.TollIDs) != 0 {
		t.Fatalf("%+v %v", free, ok)
	}
	if _, ok := graph.Path(to, from, false); ok {
		t.Fatal("a one-way road was driven backwards")
	}
	if same, ok := graph.Path(from, from, false); !ok || same.DistanceMeters != 0 {
		t.Fatalf("%+v %v", same, ok)
	}
}

func TestCityNeedsAFullCode(t *testing.T) {
	graph := testGraph(t)
	for _, code := range []string{"", "355030", "35503080", "abcdefg", "9999999"} {
		if _, ok := graph.City(code); ok {
			t.Errorf("%q was found", code)
		}
	}
	if got := graph.Cities(); len(got) != 2 || got[0].Name != "São Paulo" {
		t.Errorf("%+v", got)
	}
}

func TestDecodeRefusesDamagedFiles(t *testing.T) {
	good := encodeGraph([][]testEdge{{{1, 1, 1, 1, 1, nil}}, {}, {}})
	if _, err := DecodeGraph(good); err != nil {
		t.Fatal(err)
	}
	outside := encodeGraph([][]testEdge{{{9, 1, 1, 1, 1, nil}}, {}, {}})
	toll := encodeGraph([][]testEdge{{{1, 1, 1, 1, 1, []int{7}}}, {}, {}})
	for name, raw := range map[string][]byte{
		"magic": []byte("other"), "short": good[:len(good)-1], "long": append(slices.Clone(good), 0),
		"edge": outside, "toll": toll, "seat": encodeGraph([][]testEdge{{}}),
	} {
		if _, err := DecodeGraph(raw); !errors.Is(err, ErrBadGraph) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
