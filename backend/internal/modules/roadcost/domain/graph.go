package domain

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// ErrBadGraph means the embedded graph does not follow the abrg1 layout.
var ErrBadGraph = errors.New("road graph is not readable")

const (
	graphMagic = "abrg1\n"
	// avoidTollDeci is ten hours, the same preference the graph was built
	// with: a toll is avoided whenever another road exists.
	avoidTollDeci = 360_000
	// The straight line between a seat and its first road is driven as a
	// city street: 30% longer, at 30 km/h.
	accessFactor    = 1.3
	accessDeciPerM  = 1.2
	maxGraphStrings = 100_000
	maxGraphEdges   = 5_000_000
)

// City is a municipality seat that reaches the road network.
type City struct {
	IBGE   string
	Name   string
	UF     string
	vertex uint32
	access uint32
}

type edge struct {
	to       uint32
	meters   uint32
	deci     uint32
	tollFrom uint32
	road     uint16
	tolls    uint8
	uf       uint8
}

// Graph is the compact driving graph; it is immutable after decoding and
// safe for concurrent use.
type Graph struct {
	ufs    []string
	roads  []string
	tolls  []string
	cities map[string]City
	order  []string
	start  []uint32
	edges  []edge
	onEdge []uint16
}

// Path is the fastest road between two seats.
type Path struct {
	From, To        City
	DistanceMeters  int64
	DurationSeconds int64
	Roads           []string
	UFs             []string
	TollIDs         []string
}

type graphReader struct {
	data *bytes.Reader
	err  error
}

func (r *graphReader) number(limit uint64) uint64 {
	if r.err != nil {
		return 0
	}
	value, err := binary.ReadUvarint(r.data)
	if err != nil || value > limit {
		r.err = fmt.Errorf("%w: number at %d", ErrBadGraph, r.data.Size()-int64(r.data.Len()))
		return 0
	}
	return value
}

func (r *graphReader) text() string {
	size := r.number(200)
	if r.err != nil {
		return ""
	}
	raw := make([]byte, size)
	if n, err := r.data.Read(raw); size > 0 && (err != nil || n != len(raw)) {
		r.err = fmt.Errorf("%w: text", ErrBadGraph)
	}
	return string(raw)
}

func (r *graphReader) texts() []string {
	size := r.number(maxGraphStrings)
	values := make([]string, 0, size)
	for range size {
		if r.err != nil {
			return nil
		}
		values = append(values, r.text())
	}
	return values
}

// DecodeGraph reads the abrg1 layout written by tools/station-prep.
func DecodeGraph(raw []byte) (*Graph, error) {
	body, ok := bytes.CutPrefix(raw, []byte(graphMagic))
	if !ok {
		return nil, fmt.Errorf("%w: unknown format", ErrBadGraph)
	}
	r := &graphReader{data: bytes.NewReader(body)}
	g := &Graph{ufs: r.texts(), roads: r.texts(), tolls: r.texts()}
	cities := r.number(10_000)
	g.cities = make(map[string]City, cities)
	for range cities {
		code := r.number(9_999_999)
		city := City{IBGE: fmt.Sprintf("%07d", code), Name: r.text()}
		uf := r.number(math.MaxUint8)
		city.vertex = uint32(r.number(math.MaxUint32))
		city.access = uint32(r.number(100_000))
		if r.err != nil {
			return nil, r.err
		}
		if uf >= uint64(len(g.ufs)) {
			return nil, fmt.Errorf("%w: state of %s", ErrBadGraph, city.IBGE)
		}
		city.UF = g.ufs[uf]
		g.cities[city.IBGE] = city
		g.order = append(g.order, city.IBGE)
	}
	vertices := r.number(maxGraphEdges)
	g.start = make([]uint32, 0, vertices+1)
	for vertex := range vertices {
		g.start = append(g.start, uint32(len(g.edges)))
		for range r.number(1_000) {
			zigzag := r.number(math.MaxUint32)
			next := edge{
				meters: uint32(r.number(math.MaxUint32)),
				deci:   uint32(r.number(math.MaxUint32)),
				road:   uint16(r.number(math.MaxUint16)),
				uf:     uint8(r.number(math.MaxUint8)),
				tolls:  uint8(r.number(math.MaxUint8)),
			}
			to := int64(vertex) + (int64(zigzag>>1) ^ -int64(zigzag&1))
			next.tollFrom = uint32(len(g.onEdge))
			for range next.tolls {
				g.onEdge = append(g.onEdge, uint16(r.number(math.MaxUint16)))
			}
			if r.err != nil {
				return nil, r.err
			}
			if to < 0 || to >= int64(vertices) || int(next.road) >= len(g.roads) || len(g.edges) >= maxGraphEdges {
				return nil, fmt.Errorf("%w: edge of vertex %d", ErrBadGraph, vertex)
			}
			next.to = uint32(to)
			g.edges = append(g.edges, next)
		}
	}
	g.start = append(g.start, uint32(len(g.edges)))
	if r.err != nil {
		return nil, r.err
	}
	if r.data.Len() != 0 {
		return nil, fmt.Errorf("%w: %d bytes left", ErrBadGraph, r.data.Len())
	}
	for _, index := range g.onEdge {
		if int(index) >= len(g.tolls) {
			return nil, fmt.Errorf("%w: toll index", ErrBadGraph)
		}
	}
	for _, city := range g.cities {
		if uint64(city.vertex) >= vertices {
			return nil, fmt.Errorf("%w: seat of %s", ErrBadGraph, city.IBGE)
		}
	}
	return g, nil
}

// Cities lists the seats in the order of the file (IBGE code).
func (g *Graph) Cities() []City {
	cities := make([]City, 0, len(g.order))
	for _, code := range g.order {
		cities = append(cities, g.cities[code])
	}
	return cities
}

// City finds a seat by its seven-digit IBGE code.
func (g *Graph) City(ibge string) (City, bool) {
	if _, err := strconv.ParseUint(ibge, 10, 32); err != nil || len(ibge) != 7 {
		return City{}, false
	}
	city, ok := g.cities[ibge]
	return city, ok
}

type queued struct {
	cost   uint64
	vertex uint32
}

// queue is a binary heap; container/heap would box every element.
type queue []queued

func (q *queue) push(item queued) {
	*q = append(*q, item)
	heap := *q
	at := len(heap) - 1
	for at > 0 {
		parent := (at - 1) / 2
		if heap[parent].cost <= heap[at].cost {
			return
		}
		heap[parent], heap[at] = heap[at], heap[parent]
		at = parent
	}
}

func (q *queue) pop() queued {
	heap := *q
	top := heap[0]
	last := len(heap) - 1
	heap[0] = heap[last]
	heap = heap[:last]
	*q = heap
	at := 0
	for {
		child := 2*at + 1
		if child >= last {
			return top
		}
		if child+1 < last && heap[child+1].cost < heap[child].cost {
			child++
		}
		if heap[at].cost <= heap[child].cost {
			return top
		}
		heap[at], heap[child] = heap[child], heap[at]
		at = child
	}
}

// Path returns the fastest road between two seats, or false when no road
// connects them.
func (g *Graph) Path(from, to City, avoidTolls bool) (Path, bool) {
	return g.NewSearch().Path(from, to, avoidTolls)
}

// Search holds reusable integer buffers for one search at a time. A returned
// path keeps none of them.
type Search struct {
	graph       *Graph
	cost        []uint64
	via, origin []uint32
	pending     queue
}

// NewSearch creates one independent search slot on the immutable graph.
func (g *Graph) NewSearch() *Search {
	return &Search{graph: g}
}

// Path searches the graph. Only the cost needs to be reset because every
// reachable vertex gets a new predecessor when its cost improves.
func (work *Search) Path(from, to City, avoidTolls bool) (Path, bool) {
	g := work.graph
	if work.cost == nil {
		size := len(g.start) - 1
		work.cost = make([]uint64, size)
		work.via = make([]uint32, size)
		work.origin = make([]uint32, size)
	}
	const unseen = math.MaxUint64
	cost, via, origin := work.cost, work.via, work.origin
	for at := range cost {
		cost[at] = unseen
	}
	cost[from.vertex] = 0
	pending := append(work.pending[:0], queued{0, from.vertex})
	for len(pending) > 0 {
		next := pending.pop()
		if next.cost > cost[next.vertex] {
			continue
		}
		if next.vertex == to.vertex {
			break
		}
		for index := g.start[next.vertex]; index < g.start[next.vertex+1]; index++ {
			road := g.edges[index]
			total := next.cost + uint64(road.deci)
			if avoidTolls {
				total += uint64(road.tolls) * avoidTollDeci
			}
			if total < cost[road.to] {
				cost[road.to], via[road.to], origin[road.to] = total, index, next.vertex
				pending.push(queued{total, road.to})
			}
		}
	}
	work.pending = pending[:0]
	if cost[to.vertex] == unseen {
		return Path{}, false
	}
	var steps []uint32
	for at := to.vertex; at != from.vertex; at = origin[at] {
		steps = append(steps, via[at])
	}
	slices.Reverse(steps)
	access := float64(from.access) + float64(to.access)
	meters := int64(math.Round(access * accessFactor))
	deci := int64(math.Round(access * accessFactor * accessDeciPerM))
	path := Path{From: from, To: to, Roads: []string{}, UFs: []string{}, TollIDs: []string{}}
	byRoad := map[uint16]int64{}
	var roads []uint16
	for _, index := range steps {
		road := g.edges[index]
		meters += int64(road.meters)
		deci += int64(road.deci)
		if _, seen := byRoad[road.road]; !seen {
			roads = append(roads, road.road)
		}
		byRoad[road.road] += int64(road.meters)
		if int(road.uf) < len(g.ufs) && !slices.Contains(path.UFs, g.ufs[road.uf]) {
			path.UFs = append(path.UFs, g.ufs[road.uf])
		}
		for _, toll := range g.onEdge[road.tollFrom : road.tollFrom+uint32(road.tolls)] {
			// Booths of one plaza on consecutive stretches are one pass.
			if id := g.tolls[toll]; len(path.TollIDs) == 0 || path.TollIDs[len(path.TollIDs)-1] != id {
				path.TollIDs = append(path.TollIDs, id)
			}
		}
	}
	for _, road := range roads {
		// A road worth naming: 5% of the trip or 20 km.
		if name := g.roads[road]; name != "" && (byRoad[road] >= 20_000 || byRoad[road]*20 >= meters) {
			path.Roads = append(path.Roads, name)
		}
	}
	path.DistanceMeters, path.DurationSeconds = meters, (deci+5)/10
	return path, true
}
