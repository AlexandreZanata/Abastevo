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
	rate, err := testFloor().Rate(FreightClass{Axles: 5, Cargo: "GENERAL", Combination: true})
	if err != nil {
		t.Fatal(err)
	}
	quote, err := rate.Quote(408_000, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := FreightQuote{Table: "A", AxlesUsed: 5, Displacement: 278_599, Loading: 65_756, Floor: 344_355}
	if quote != want {
		t.Fatalf("got %+v, want %+v", quote, want)
	}
	back, err := rate.Quote(408_000, 408_000)
	if err != nil || back.EmptyReturn != 256_311 || back.Floor != want.Floor+256_311 {
		t.Fatalf("empty return: %+v, %v", back, err)
	}
}

func TestQuoteUsesTheNextLowerThenHigherAxleColumn(t *testing.T) {
	for axles, used := range map[int]int{2: 5, 5: 5, 7: 6, 8: 6, 9: 9} {
		rate, err := testFloor().Rate(FreightClass{Axles: axles, Cargo: "GENERAL", Combination: true})
		if err != nil {
			t.Fatal(err)
		}
		quote, err := rate.Quote(1_000, 0)
		if err != nil || quote.AxlesUsed != used {
			t.Errorf("%d axles: got %d (%v), want %d", axles, quote.AxlesUsed, err, used)
		}
	}
}

func TestQuoteRefusesWhatTheActDoesNotCover(t *testing.T) {
	for _, class := range []FreightClass{
		{Axles: 5, Cargo: "PETS", Combination: true},
		{Axles: 5, Cargo: "GENERAL", Combination: false},
		{Axles: 10, Cargo: "GENERAL", Combination: true},
		{Axles: 1, Cargo: "GENERAL", Combination: true},
	} {
		if _, err := testFloor().Rate(class); !errors.Is(err, ErrUnsupportedFreight) {
			t.Errorf("%+v: got %v", class, err)
		}
	}
	rate, err := testFloor().Rate(FreightClass{Axles: 5, Cargo: "GENERAL", Combination: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]int64{{0, 0}, {MaxDistanceMeters + 1, 0}, {1_000, -1}, {1_000, MaxDistanceMeters + 1}} {
		if _, err := rate.Quote(d[0], d[1]); !errors.Is(err, ErrUnsupportedFreight) {
			t.Errorf("%v: got %v", d, err)
		}
	}
	if _, err := (FreightRate{}).Quote(1000, 0); !errors.Is(err, ErrUnsupportedFreight) {
		t.Fatal("an unselected rate cannot produce a free trip")
	}
}

func TestQuoteUsesIndependentEmptyReturnDistance(t *testing.T) {
	rate, err := testFloor().Rate(FreightClass{Axles: 5, Cargo: "GENERAL", Combination: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := rate.Quote(408_000, 410_000)
	// 410 km × 6.8284 BRL/km × 92%, rounded once to centavos.
	want := FreightQuote{Table: "A", AxlesUsed: 5, Displacement: 278_599, Loading: 65_756, EmptyReturn: 257_567, Floor: 601_922}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
}

// Exercise every subset of the published axle range, including an empty row.
func TestAxleColumnInEverySparseRow(t *testing.T) {
	const width = MaxAxles - MinAxles + 1
	for mask := 0; mask < 1<<width; mask++ {
		row := make(map[int]Coefficients)
		for i := range width {
			if mask&(1<<i) != 0 {
				row[MinAxles+i] = Coefficients{}
			}
		}
		for axles := MinAxles; axles <= MaxAxles; axles++ {
			want := 0
			for column := MinAxles; column <= MaxAxles; column++ {
				if _, stored := row[column]; stored && (want == 0 || column <= axles) {
					want = column
				}
			}
			if got, ok := axleColumn(row, axles); got != want || ok != (want != 0) {
				t.Fatalf("row %b with %d axles: got %d, %t, want %d", mask, axles, got, ok, want)
			}
		}
	}
}

func TestAxleLookupNeedsNoTemporaryAllocation(t *testing.T) {
	// The general freight row has seven columns and uses seven for eight axles.
	row := map[int]Coefficients{2: {}, 3: {}, 4: {}, 5: {}, 6: {}, 7: {}, 9: {}}
	allocs := testing.AllocsPerRun(100, func() {
		for _, axles := range []int{5, 8} {
			if _, found := axleColumn(row, axles); !found {
				t.Fatalf("no column for %d axles", axles)
			}
		}
	})
	if allocs != 0 {
		t.Errorf("exact and fallback lookups allocated %.0f times", allocs)
	}
}
