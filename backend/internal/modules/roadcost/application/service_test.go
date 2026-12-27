package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

const (
	saoPaulo = "3550308"
	rio      = "3304557"
	curitiba = "4106902"
	manaus   = "1302603"
	noronha  = "2605459"
)

func service(t *testing.T) *application.Service {
	t.Helper()
	s, err := application.New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotRefusesAFileThatIsNotInTheManifest(t *testing.T) {
	changed := fstest.MapFS{}
	entries, err := fs.ReadDir(snapshot.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		body, err := fs.ReadFile(snapshot.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		changed[entry.Name()] = &fstest.MapFile{Data: body}
	}
	if _, err := application.New(changed); err != nil {
		t.Fatalf("an exact copy must load: %v", err)
	}
	changed["tolls.json"].Data = bytes.Replace(changed["tolls.json"].Data, []byte("BR-116"), []byte("BR-117"), 1)
	if _, err := application.New(changed); err == nil {
		t.Fatal("a changed catalog must stop the start")
	}
}

// Every public list declares its format, date and source, and every toll
// follows B-BR-ROAD-01/02: a price has a source, or is unknown.
func TestSnapshotTollsAreAlwaysAttributed(t *testing.T) {
	s := service(t)
	if len(s.Tolls()) < 500 {
		t.Fatalf("only %d tolls", len(s.Tolls()))
	}
	for _, toll := range s.Tolls() {
		if toll.Car != nil && (toll.PriceSource == nil || toll.PriceStatus == domain.StatusUnknown) {
			t.Errorf("%s has a price without a source", toll.ID)
		}
		if toll.Lat < -34 || toll.Lat > 6 || toll.Lon < -75 || toll.Lon > -34 {
			t.Errorf("%s is outside Brazil", toll.ID)
		}
	}
	for _, name := range []string{"tolls", "operators", "vehicles", "energy", "motor-oils", "freight-floor", "cities"} {
		document, ok := s.Document(name)
		if !ok || !json.Valid(document.Body) || document.ETag == "" {
			t.Errorf("%s is not served", name)
		}
	}
}

func TestTripSumsTollsOfTheFastestRoad(t *testing.T) {
	s := service(t)
	trip, err := s.Trip(t.Context(), saoPaulo, rio, false)
	if err != nil {
		t.Fatal(err)
	}
	if km := trip.Path.DistanceMeters / 1_000; km < 400 || km > 480 {
		t.Fatalf("São Paulo to Rio is %d km", km)
	}
	if len(trip.Tolls) == 0 || trip.Path.UFs[0] != "SP" || trip.Path.UFs[len(trip.Path.UFs)-1] != "RJ" {
		t.Fatalf("unexpected route: %d tolls, %v", len(trip.Tolls), trip.Path.UFs)
	}
	again, err := s.Trip(t.Context(), saoPaulo, rio, false)
	if err != nil || again.Path.DistanceMeters != trip.Path.DistanceMeters {
		t.Fatalf("a repeated question must give the same answer: %v", err)
	}
	free, err := s.Trip(t.Context(), saoPaulo, rio, true)
	if err != nil || len(free.Tolls) >= len(trip.Tolls) || free.Path.DurationSeconds < trip.Path.DurationSeconds {
		t.Fatalf("avoiding tolls gave %d tolls (%v)", len(free.Tolls), err)
	}
}

func TestTripRefusals(t *testing.T) {
	s := service(t)
	for name, c := range map[string]struct {
		from, to string
		want     error
	}{
		"unknown": {saoPaulo, "9999999", application.ErrUnknownMunicipality},
		"same":    {saoPaulo, saoPaulo, application.ErrInvalid},
		"empty":   {"", rio, application.ErrUnknownMunicipality},
		"no road": {saoPaulo, noronha, application.ErrNoRoute},
	} {
		if _, err := s.Trip(t.Context(), c.from, c.to, false); !errors.Is(err, c.want) && !(name == "no road" && errors.Is(err, application.ErrUnknownMunicipality)) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Trip(stopped, manaus, curitiba, false); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, application.ErrNoRoute) {
		t.Errorf("a cancelled question gave %v", err)
	}
}

func TestTripCostKeepsPartsApartAndRoutesTheWayBack(t *testing.T) {
	s := service(t)
	car, _ := domain.ParseVehicleClass("CAR")
	question := application.TripCostQuestion{From: saoPaulo, To: curitiba, Vehicle: car, KmLTenths: 120, PriceMilli: 6_090}
	one, err := s.TripCost(t.Context(), question)
	if err != nil {
		t.Fatal(err)
	}
	if one.Back != nil || one.Total != one.Tolls.Amount+one.Energy.Cost || one.Tolls.Amount == 0 {
		t.Fatalf("one way: %+v", one)
	}
	question.RoundTrip = true
	both, err := s.TripCost(t.Context(), question)
	if err != nil {
		t.Fatal(err)
	}
	if both.Back == nil || both.DistanceMeters != one.DistanceMeters+both.Back.Path.DistanceMeters {
		t.Fatalf("round trip distance: %d", both.DistanceMeters)
	}
	if both.Tolls.Amount != one.Tolls.Amount+domain.SumTolls(both.Back.Tolls, car, false).Amount {
		t.Fatal("the way back must charge its own tolls")
	}
	question.PriceMilli = 0
	if _, err := s.TripCost(t.Context(), question); !errors.Is(err, application.ErrInvalid) {
		t.Fatalf("consumption without price gave %v", err)
	}
}

func TestFreightAddsTollsToTheFloorAndAcceptsATypedDistance(t *testing.T) {
	s := service(t)
	routed, err := s.Freight(t.Context(), application.FreightQuestion{From: saoPaulo, To: rio, Axles: 5, Cargo: "GENERAL", Combination: true, EmptyReturn: true, DieselPriceMilli: 6_000, DieselKmLTenths: 25})
	if err != nil {
		t.Fatal(err)
	}
	if routed.Toll == 0 || routed.Return == nil || routed.Diesel == nil || routed.Quote.EmptyReturn == 0 {
		t.Fatalf("incomplete answer: %+v", routed)
	}
	typed, err := s.Freight(t.Context(), application.FreightQuestion{DistanceMeters: 100_000, TypedToll: 1_234, Axles: 5, Cargo: "GENERAL", Combination: true})
	if err != nil || typed.Trip != nil || typed.Toll != 1_234 || typed.Quote.Floor <= 0 {
		t.Fatalf("typed distance: %+v (%v)", typed, err)
	}
	for name, question := range map[string]application.FreightQuestion{
		"both origins": {From: saoPaulo, To: rio, DistanceMeters: 1, Axles: 5, Cargo: "GENERAL", Combination: true},
		"one axle":     {DistanceMeters: 100_000, Axles: 1, Cargo: "GENERAL", Combination: true},
		"cargo":        {DistanceMeters: 100_000, Axles: 5, Cargo: "GOLD", Combination: true},
		"half diesel":  {DistanceMeters: 100_000, Axles: 5, Cargo: "GENERAL", Combination: true, DieselPriceMilli: 1},
	} {
		if _, err := s.Freight(t.Context(), question); !errors.Is(err, application.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestPagesCoverEveryRecordOnce(t *testing.T) {
	s := service(t)
	seen := map[string]bool{}
	after := ""
	for {
		items, next := s.TollPage(application.TollFilter{UF: "PR"}, after, 7)
		for _, item := range items {
			var toll struct{ ID, UF string }
			if err := json.Unmarshal(item, &toll); err != nil || toll.UF != "PR" || seen[toll.ID] {
				t.Fatalf("unexpected record %s (%v)", item, err)
			}
			seen[toll.ID] = true
		}
		if next == "" {
			break
		}
		after = next
	}
	total := 0
	for _, toll := range s.Tolls() {
		if toll.UF != nil && *toll.UF == "PR" {
			total++
			if _, ok := s.TollRecord(toll.ID); !ok {
				t.Errorf("%s is not found by id", toll.ID)
			}
		}
	}
	if total == 0 || len(seen) != total {
		t.Fatalf("pages gave %d of %d tolls", len(seen), total)
	}
	if _, ok := s.TollRecord("does-not-exist"); ok {
		t.Fatal("an unknown id was found")
	}
	items, _ := s.VehiclePage(application.VehicleFilter{Brand: "fiat", Text: "argo 1.0"}, "", 50)
	if len(items) == 0 || !strings.Contains(strings.ToLower(string(items[0])), "argo") {
		t.Fatalf("vehicle search gave %d", len(items))
	}
}

// B-BR-ROAD-06: reverse roads can have a different length. The floor uses
// that distance, as the return tolls and diesel estimate already do.
func TestFreightEmptyReturnTakesTheReverseRoad(t *testing.T) {
	s := service(t)
	for _, pair := range [][2]string{{saoPaulo, rio}, {rio, saoPaulo}} {
		q := application.FreightQuestion{From: pair[0], To: pair[1], Axles: 5, Cargo: "GENERAL", Combination: true, EmptyReturn: true, DieselPriceMilli: 6_200, DieselKmLTenths: 25}
		got, err := s.Freight(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		back, err := s.Trip(t.Context(), q.To, q.From, q.AvoidTolls)
		if err != nil || back.Path.DistanceMeters == got.DistanceMeters {
			t.Fatalf("need an asymmetric road, got %d and %d: %v", got.DistanceMeters, back.Path.DistanceMeters, err)
		}
		typed, err := s.Freight(t.Context(), application.FreightQuestion{
			DistanceMeters: back.Path.DistanceMeters, Axles: q.Axles, Cargo: q.Cargo, Combination: true, EmptyReturn: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		oneWay := q
		oneWay.EmptyReturn = false
		out, err := s.Freight(t.Context(), oneWay)
		if err != nil || out.DistanceMeters != got.DistanceMeters || out.Toll != got.Toll ||
			out.Quote.Loading != got.Quote.Loading || out.Quote.Displacement != got.Quote.Displacement {
			t.Fatalf("return changed the outbound leg: %v", err)
		}
		fuel, err := domain.TripCostRequest{
			DistanceMeters: out.DistanceMeters + back.Path.DistanceMeters,
			KmLTenths:      q.DieselKmLTenths, PriceMilli: q.DieselPriceMilli,
		}.Energy()
		if err != nil || got.Diesel == nil || *got.Diesel != fuel {
			t.Fatalf("diesel must cover both legs: %v", err)
		}
		want := typed.Quote.EmptyReturn
		t.Logf("%s to %s: out=%d m, back=%d m, empty=%d, want=%d centavos", q.From, q.To, got.DistanceMeters, back.Path.DistanceMeters, got.Quote.EmptyReturn, want)
		if got.Quote.EmptyReturn != want || got.Quote.Floor != got.Quote.Displacement+got.Quote.Loading+want {
			t.Errorf("wrong empty return or floor: %+v", got.Quote)
		}
	}
}
