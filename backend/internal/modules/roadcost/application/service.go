// Package application answers road-cost questions from the reviewed snapshot.
package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
)

// Errors the transports translate.
var (
	ErrUnknownMunicipality = errors.New("municipality without a road in the graph")
	ErrNoRoute             = errors.New("no road connects the municipalities")
	ErrInvalid             = errors.New("invalid road-cost request")
	ErrBusy                = errors.New("too many route searches")
)

// Catalog names served as whole documents.
const (
	CatalogTolls        = "tolls"
	CatalogOperators    = "operators"
	CatalogVehicles     = "vehicles"
	CatalogEnergy       = "energy"
	CatalogMotorOils    = "motor-oils"
	CatalogFreightFloor = "freight-floor"
	CatalogCities       = "cities"
)

const (
	graphFile = "road-graph.bin"
	// maxCachedPaths bounds the memory of repeated questions.
	maxCachedPaths = 4_096
	// parallelPaths keeps route searches from taking the whole pod; the
	// public routes and the paid API have this many each.
	parallelPaths = 2
	// pathWait is how long a question waits for its turn.
	pathWait = 5 * time.Second
)

// Attribution names every source behind a route with tolls.
const Attribution = "© colaboradores do OpenStreetMap (ODbL); tarifas federais e piso de frete: ANTT"

// Document is one immutable JSON catalog and its entity tag.
type Document struct {
	Body []byte
	ETag string
}

type pathKey struct {
	from, to string
	avoid    bool
}

// Service shares immutable data, a bounded path cache and exclusive search slots.
type Service struct {
	documents   map[string]Document
	nextEnergy  Document
	flagFrom    time.Time
	graphBytes  Document
	generatedOn string
	tolls       []domain.Toll
	byID        map[string]domain.Toll
	tollRecords []Record
	vehicles    []Record
	floor       domain.FreightFloor
	graph       *domain.Graph
	slots       chan *domain.Search
	wait        time.Duration
	paths       *pathCache
}

type pathCache struct {
	mu    sync.Mutex
	paths map[pathKey]domain.Path
}

// WithOwnSlots returns the same service with search slots of its own, so the
// anonymous routes can never hold the ones of the paid API.
func (s *Service) WithOwnSlots() *Service {
	own := *s
	own.slots = searchSlots(s.graph)
	return &own
}

func searchSlots(graph *domain.Graph) chan *domain.Search {
	slots := make(chan *domain.Search, parallelPaths)
	for range parallelPaths {
		slots <- graph.NewSearch()
	}
	return slots
}

type manifest struct {
	GeneratedOn string `json:"generated_on"`
	Files       map[string]struct {
		SHA256 string `json:"sha256"`
	} `json:"files"`
}

// New reads and verifies the snapshot; a file that does not match the
// manifest stops the start instead of serving a mixed edition.
func New(files fs.FS) (*Service, error) {
	raw, err := fs.ReadFile(files, "manifest.json")
	if err != nil {
		return nil, fmt.Errorf("road-costs manifest: %w", err)
	}
	var listed manifest
	if err := json.Unmarshal(raw, &listed); err != nil {
		return nil, fmt.Errorf("road-costs manifest: %w", err)
	}
	s := &Service{
		documents: map[string]Document{}, generatedOn: listed.GeneratedOn, byID: map[string]domain.Toll{},
		wait:  pathWait,
		paths: &pathCache{paths: map[pathKey]domain.Path{}},
	}
	bodies := map[string][]byte{}
	filesToCheck := []string{CatalogTolls + ".json", CatalogOperators + ".json", CatalogVehicles + ".json", CatalogEnergy + ".json", CatalogMotorOils + ".json", CatalogFreightFloor + ".json", graphFile}
	if _, present := listed.Files[energyNextFile]; present {
		filesToCheck = append(filesToCheck, energyNextFile)
	}
	for _, name := range filesToCheck {
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("road-costs %s: %w", name, err)
		}
		sum := sha256.Sum256(body)
		if digest := hex.EncodeToString(sum[:]); digest != listed.Files[name].SHA256 {
			return nil, fmt.Errorf("road-costs %s does not match the manifest", name)
		}
		bodies[name] = body
	}
	for _, name := range []string{CatalogTolls, CatalogOperators, CatalogVehicles, CatalogEnergy, CatalogMotorOils, CatalogFreightFloor} {
		s.documents[name] = document(bodies[name+".json"])
	}
	if next, present := bodies[energyNextFile]; present {
		if err := s.prepareEnergy(next); err != nil {
			return nil, fmt.Errorf("road-costs: %w", err)
		}
	}
	s.graphBytes = document(bodies[graphFile])
	var catalog struct {
		Tolls []domain.Toll `json:"tolls"`
	}
	if err := json.Unmarshal(bodies[CatalogTolls+".json"], &catalog); err != nil {
		return nil, fmt.Errorf("road-costs tolls: %w", err)
	}
	if s.tollRecords, err = records(bodies[CatalogTolls+".json"], "tolls", func(row recordRow) map[string]string {
		return map[string]string{"uf": row.UF, "road": row.Road, "operator_id": row.OperatorID, "kind": row.Kind}
	}); err != nil {
		return nil, err
	}
	if s.vehicles, err = records(bodies[CatalogVehicles+".json"], "vehicles", func(row recordRow) map[string]string {
		return map[string]string{"brand": Fold(row.Brand), "model": Fold(row.Model), "text": Fold(row.Brand + " " + row.Model + " " + row.Version)}
	}); err != nil {
		return nil, err
	}
	s.tolls = catalog.Tolls
	for _, toll := range catalog.Tolls {
		s.byID[toll.ID] = toll
	}
	if err := json.Unmarshal(bodies[CatalogFreightFloor+".json"], &s.floor); err != nil {
		return nil, fmt.Errorf("road-costs freight floor: %w", err)
	}
	if s.graph, err = domain.DecodeGraph(bodies[graphFile]); err != nil {
		return nil, err
	}
	s.slots = searchSlots(s.graph)
	cities := make([][3]string, 0)
	for _, city := range s.graph.Cities() {
		cities = append(cities, [3]string{city.IBGE, city.Name, city.UF})
	}
	sort.Slice(cities, func(a, b int) bool { return cities[a][0] < cities[b][0] })
	body, err := json.Marshal(map[string]any{"format": "abastevo.road-cities-v1", "generated_on": s.generatedOn, "cities": cities})
	if err != nil {
		return nil, fmt.Errorf("road-costs cities: %w", err)
	}
	s.documents[CatalogCities] = document(body)
	return s, nil
}

func document(body []byte) Document {
	sum := sha256.Sum256(body)
	return Document{Body: body, ETag: `"` + hex.EncodeToString(sum[:16]) + `"`}
}

// Document returns one catalog.
func (s *Service) Document(name string) (Document, bool) {
	if name == CatalogEnergy {
		return s.energyAt(time.Now()), true
	}
	found, ok := s.documents[name]
	return found, ok
}

// GraphFile is the open derived graph (ODbL), offered next to the tolls.
func (s *Service) GraphFile() Document { return s.graphBytes }

// GeneratedOn is the snapshot date.
func (s *Service) GeneratedOn() string { return s.generatedOn }

// Tolls is the parsed catalog, in id order. Callers must not change it.
func (s *Service) Tolls() []domain.Toll { return s.tolls }

// Toll finds one toll.
func (s *Service) Toll(id string) (domain.Toll, bool) {
	toll, ok := s.byID[id]
	return toll, ok
}

// Floor is the freight act in force.
func (s *Service) Floor() domain.FreightFloor { return s.floor }

// Trip is a route between two seats with its tolls.
type Trip struct {
	Path  domain.Path
	Tolls []domain.Toll
}

// Trip finds the fastest road between two municipalities.
func (s *Service) Trip(ctx context.Context, from, to string, avoidTolls bool) (Trip, error) {
	origin, ok := s.graph.City(from)
	if !ok {
		return Trip{}, ErrUnknownMunicipality
	}
	destination, ok := s.graph.City(to)
	if !ok {
		return Trip{}, ErrUnknownMunicipality
	}
	if from == to {
		return Trip{}, ErrInvalid
	}
	path, err := s.path(ctx, pathKey{from, to, avoidTolls}, origin, destination)
	if err != nil {
		return Trip{}, err
	}
	trip := Trip{Path: path, Tolls: make([]domain.Toll, 0, len(path.TollIDs))}
	for _, id := range path.TollIDs {
		if toll, ok := s.byID[id]; ok {
			trip.Tolls = append(trip.Tolls, toll)
		}
	}
	return trip, nil
}

func (s *Service) path(ctx context.Context, key pathKey, from, to domain.City) (domain.Path, error) {
	s.paths.mu.Lock()
	path, ok := s.paths.paths[key]
	s.paths.mu.Unlock()
	if ok {
		return path, nil
	}
	turn := time.NewTimer(s.wait)
	defer turn.Stop()
	var search *domain.Search
	select {
	case search = <-s.slots:
		defer func() { s.slots <- search }()
	case <-turn.C:
		return domain.Path{}, ErrBusy
	case <-ctx.Done():
		return domain.Path{}, ctx.Err()
	}
	path, ok = search.Path(from, to, key.avoid)
	if !ok {
		return domain.Path{}, ErrNoRoute
	}
	s.paths.mu.Lock()
	defer s.paths.mu.Unlock()
	if len(s.paths.paths) >= maxCachedPaths {
		clear(s.paths.paths)
	}
	s.paths.paths[key] = path
	return path, nil
}

// FreightQuestion joins the act with a route or a typed distance.
type FreightQuestion struct {
	From, To   string
	AvoidTolls bool
	// DistanceMeters is used only when From and To are empty.
	DistanceMeters int64
	// TypedToll is the toll a person knows, for a typed distance.
	TypedToll        int64
	Axles            int
	Cargo            string
	Combination      bool
	HighPerformance  bool
	EmptyReturn      bool
	DieselPriceMilli int64
	DieselKmLTenths  int64
}

// FreightAnswer keeps the floor, the tolls and the diesel apart.
type FreightAnswer struct {
	Quote          domain.FreightQuote
	DistanceMeters int64
	Toll           int64
	Totals         domain.TollTotals
	// Return is the toll of the empty return, nil without one.
	Return *domain.TollTotals
	Trip   *Trip
	Diesel *domain.TripEnergy
}

// Freight applies B-BR-ROAD-06.
func (s *Service) Freight(ctx context.Context, q FreightQuestion) (FreightAnswer, error) {
	class, ok := domain.CommercialClass(q.Axles)
	if !ok || q.TypedToll < 0 || q.TypedToll > 10_000_000 || (q.DieselPriceMilli > 0) != (q.DieselKmLTenths > 0) {
		return FreightAnswer{}, ErrInvalid
	}
	rate, err := s.floor.Rate(domain.FreightClass{
		Axles: q.Axles, Cargo: q.Cargo, Combination: q.Combination, HighPerformance: q.HighPerformance,
	})
	if err != nil {
		return FreightAnswer{}, ErrInvalid
	}
	answer := FreightAnswer{DistanceMeters: q.DistanceMeters, Toll: q.TypedToll}
	if q.From != "" || q.To != "" {
		if q.DistanceMeters != 0 || q.TypedToll != 0 {
			return FreightAnswer{}, ErrInvalid
		}
		trip, err := s.Trip(ctx, q.From, q.To, q.AvoidTolls)
		if err != nil {
			return FreightAnswer{}, err
		}
		answer.Trip = &trip
		answer.DistanceMeters = trip.Path.DistanceMeters
		answer.Totals = domain.SumTolls(trip.Tolls, class, false)
		answer.Toll = answer.Totals.Amount
	}
	var back int64
	if q.EmptyReturn {
		back = answer.DistanceMeters
		if answer.Trip != nil {
			trip, err := s.Trip(ctx, q.To, q.From, q.AvoidTolls)
			if err != nil {
				return FreightAnswer{}, err
			}
			back = trip.Path.DistanceMeters
			tolls := domain.SumTolls(trip.Tolls, class, false)
			answer.Return = &tolls
		}
	}
	answer.Quote, err = rate.Quote(answer.DistanceMeters, back)
	if err != nil {
		return FreightAnswer{}, ErrInvalid
	}
	if q.DieselPriceMilli > 0 {
		energy, err := domain.TripCostRequest{DistanceMeters: answer.DistanceMeters + back, KmLTenths: q.DieselKmLTenths, PriceMilli: q.DieselPriceMilli}.Energy()
		if err != nil {
			return FreightAnswer{}, ErrInvalid
		}
		answer.Diesel = &energy
	}
	return answer, nil
}

// TripCostQuestion asks what one trip costs for one vehicle.
type TripCostQuestion struct {
	From, To   string
	AvoidTolls bool
	RoundTrip  bool
	Weekend    bool
	Vehicle    domain.VehicleClass
	// KmLTenths and PriceMilli are both zero when only tolls are wanted.
	KmLTenths  int64
	PriceMilli int64
}

// TripCostAnswer keeps every part apart; Back is nil on a one-way trip.
type TripCostAnswer struct {
	Out            Trip
	Back           *Trip
	DistanceMeters int64
	Tolls          domain.TollTotals
	Energy         *domain.TripEnergy
	Total          int64
}

// TripCost applies B-BR-ROAD-05. The way back is its own route, so a charge
// that exists in one direction only is counted once.
func (s *Service) TripCost(ctx context.Context, q TripCostQuestion) (TripCostAnswer, error) {
	if (q.KmLTenths > 0) != (q.PriceMilli > 0) {
		return TripCostAnswer{}, ErrInvalid
	}
	out, err := s.Trip(ctx, q.From, q.To, q.AvoidTolls)
	if err != nil {
		return TripCostAnswer{}, err
	}
	answer := TripCostAnswer{Out: out, DistanceMeters: out.Path.DistanceMeters, Tolls: domain.SumTolls(out.Tolls, q.Vehicle, q.Weekend)}
	if q.RoundTrip {
		back, err := s.Trip(ctx, q.To, q.From, q.AvoidTolls)
		if err != nil {
			return TripCostAnswer{}, err
		}
		answer.Back = &back
		answer.DistanceMeters += back.Path.DistanceMeters
		answer.Tolls = answer.Tolls.Plus(domain.SumTolls(back.Tolls, q.Vehicle, q.Weekend))
	}
	answer.Total = answer.Tolls.Amount
	if q.KmLTenths > 0 {
		energy, err := domain.TripCostRequest{DistanceMeters: answer.DistanceMeters, KmLTenths: q.KmLTenths, PriceMilli: q.PriceMilli}.Energy()
		if err != nil {
			return TripCostAnswer{}, ErrInvalid
		}
		answer.Energy = &energy
		answer.Total += energy.Cost
	}
	return answer, nil
}
