package http_test

import (
	"bytes"
	"encoding/json"
	"testing"

	roadhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
)

func sampleRoute() (domain.FreightFloor, application.FreightQuestion, application.FreightAnswer) {
	trip := application.Trip{Path: domain.Path{
		From:  domain.City{IBGE: "1234567", Name: "Origem", UF: "SP"},
		To:    domain.City{IBGE: "2345678", Name: "Fim", UF: "RJ"},
		Roads: []string{"BR-101"}, UFs: []string{"SP", "RJ"},
		DistanceMeters: 100000, DurationSeconds: 6400,
	}, Tolls: []domain.Toll{}}
	return domain.FreightFloor{Act: "Test", EffectiveFrom: "2026-01-01", SourceURL: "https://example.invalid"},
		application.FreightQuestion{Cargo: "GENERAL", Axles: 5, DieselPriceMilli: 6000, DieselKmLTenths: 25},
		application.FreightAnswer{Quote: domain.FreightQuote{Table: "A", AxlesUsed: 5, Displacement: 72000, Loading: 3399, EmptyReturn: 22000, Floor: 97399},
			DistanceMeters: 100000, Toll: 5025, Totals: domain.TollTotals{Unknown: 2, ByDistance: 1},
			Return: &domain.TollTotals{Amount: 0, ByDistance: 1}, Trip: &trip, Diesel: &domain.TripEnergy{VolumeMilli: 40000, Cost: 24000}}
}

// Both the public API and paid quotes use this wire form. Field order and
// explicit nulls matter because the ETag covers the exact response bytes.
func TestRouteAndFreightResponseBytes(t *testing.T) {
	floor, q, answer := sampleRoute()
	const date = "2026-01-02"
	expectedTrip := map[string]any{
		"attribution": application.Attribution, "generated_on": date, "distance_m": 100000, "duration_s": 6400,
		"from":  map[string]string{"ibge": "1234567", "name": "Origem", "uf": "SP"},
		"to":    map[string]string{"ibge": "2345678", "name": "Fim", "uf": "RJ"},
		"roads": []string{"BR-101"}, "ufs": []string{"SP", "RJ"}, "tolls": []domain.Toll{},
		"totals": map[string]int{"car": 0, "moto": 0, "axle": 0, "priced": 0, "unknown": 0, "unknown_moto": 0, "unknown_axle": 0, "unconfirmed": 0, "by_distance": 0},
	}
	expected := map[string]any{
		"act": "Test", "effective_from": "2026-01-01", "source_url": "https://example.invalid",
		"attribution": application.Attribution, "generated_on": date, "cargo": "GENERAL", "axles": 5, "axles_used": 5,
		"table": "A", "distance_m": 100000, "displacement": 72000, "loading": 3399, "empty_return": 22000, "floor": 97399,
		"toll": 5025, "toll_unknown": 3, "toll_return": 0, "toll_return_unknown": 1, "total": 102424,
		"trip": expectedTrip, "diesel": map[string]int{"liters_milli": 40000, "cost": 24000, "price_milli": 6000, "km_l_tenths": 25},
	}
	check := func(response, expected any) {
		t.Helper()
		got, err := json.Marshal(response)
		want, refErr := json.Marshal(expected)
		if err != nil || refErr != nil || !bytes.Equal(got, want) {
			t.Fatalf("response %s (%v), want %s (%v)", got, err, want, refErr)
		}
	}
	check(roadhttp.TripBody(*answer.Trip, date), expectedTrip)
	check(roadhttp.FreightBody(floor, q, answer, date), expected)
	answer.Return, answer.Trip, answer.Diesel = nil, nil, nil
	expected["toll_return"], expected["toll_return_unknown"], expected["trip"], expected["diesel"] = nil, nil, nil, nil
	check(roadhttp.FreightBody(floor, q, answer, date), expected)
}

func TestFreightResponseAllocationBudget(t *testing.T) {
	floor, q, answer := sampleRoute()
	if n := testing.AllocsPerRun(100, func() {
		if _, err := json.Marshal(roadhttp.FreightBody(floor, q, answer, "2026-01-02")); err != nil {
			t.Fatal(err)
		}
	}); n > 24 {
		t.Fatalf("freight encoding allocated %.1f objects", n)
	}
}

func BenchmarkOtherRoadResponses(b *testing.B) {
	floor, q, answer := sampleRoute()
	for _, tc := range []struct {
		name  string
		build func() any
	}{
		{"trip", func() any { return roadhttp.TripBody(*answer.Trip, "2026-01-02") }},
		{"freight", func() any { return roadhttp.FreightBody(floor, q, answer, "2026-01-02") }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := json.Marshal(tc.build()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
