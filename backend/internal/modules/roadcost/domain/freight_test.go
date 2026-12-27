package domain

import (
	"errors"
	"testing"
)

func testFloor() FreightFloor {
	return FreightFloor{Act: "Portaria SUROC 22/2026", Tables: []FreightTable{
		{Code: "A", Combination: true, Rows: []CargoRow{
			{Cargo: "GENERAL", Axles: map[int]Coefficients{5: {68_284, 65_756}, 6: {75_347, 67_193}, 9: {94_114, 106_706}}},
		}},
		{Code: "C", Combination: true, HighPerformance: true, Rows: []CargoRow{
			{Cargo: "GENERAL", Axles: map[int]Coefficients{5: {60_000, 20_000}}},
		}},
	}}
}

func TestQuoteFollowsTheOfficialFormula(t *testing.T) {
	quote, err := testFloor().Quote(FreightRequest{DistanceMeters: 408_000, Axles: 5, Cargo: "GENERAL", Combination: true})
	if err != nil {
		t.Fatal(err)
	}
	want := FreightQuote{Table: "A", AxlesUsed: 5, Displacement: 278_599, Loading: 65_756, Floor: 344_355}
	if quote != want {
		t.Fatalf("got %+v, want %+v", quote, want)
	}
	back, err := testFloor().Quote(FreightRequest{DistanceMeters: 408_000, Axles: 5, Cargo: "GENERAL", Combination: true, EmptyReturnMeters: 408_000})
	if err != nil || back.EmptyReturn != 256_311 || back.Floor != want.Floor+256_311 {
		t.Fatalf("empty return: %+v, %v", back, err)
	}
}

func TestQuoteUsesTheNextLowerThenHigherAxleColumn(t *testing.T) {
	for axles, used := range map[int]int{2: 5, 5: 5, 7: 6, 8: 6, 9: 9} {
		quote, err := testFloor().Quote(FreightRequest{DistanceMeters: 1_000, Axles: axles, Cargo: "GENERAL", Combination: true})
		if err != nil || quote.AxlesUsed != used {
			t.Errorf("%d axles: got %d (%v), want %d", axles, quote.AxlesUsed, err, used)
		}
	}
}

func TestQuoteRefusesWhatTheActDoesNotCover(t *testing.T) {
	good := FreightRequest{DistanceMeters: 1_000, Axles: 5, Cargo: "GENERAL", Combination: true}
	for name, change := range map[string]func(*FreightRequest){
		"cargo":           func(r *FreightRequest) { r.Cargo = "PETS" },
		"table":           func(r *FreightRequest) { r.Combination = false },
		"distance":        func(r *FreightRequest) { r.DistanceMeters = 0 },
		"negative return": func(r *FreightRequest) { r.EmptyReturnMeters = -1 },
		"return too far":  func(r *FreightRequest) { r.EmptyReturnMeters = MaxDistanceMeters + 1 },
		"too far":         func(r *FreightRequest) { r.DistanceMeters = MaxDistanceMeters + 1 },
		"axles":           func(r *FreightRequest) { r.Axles = 10 },
	} {
		req := good
		change(&req)
		if _, err := testFloor().Quote(req); !errors.Is(err, ErrUnsupportedFreight) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestQuoteUsesIndependentEmptyReturnDistance(t *testing.T) {
	q := FreightRequest{DistanceMeters: 408_000, EmptyReturnMeters: 410_000, Axles: 5, Cargo: "GENERAL", Combination: true}
	got, err := testFloor().Quote(q)
	// 410 km × 6.8284 BRL/km × 92%, rounded once to centavos.
	want := FreightQuote{Table: "A", AxlesUsed: 5, Displacement: 278_599, Loading: 65_756, EmptyReturn: 257_567, Floor: 601_922}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
}
