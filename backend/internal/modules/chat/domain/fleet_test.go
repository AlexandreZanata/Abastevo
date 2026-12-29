package domain

import (
	"math"
	"testing"
)

func TestFleetBudgetRoundsOnlyTheMonthlyCost(t *testing.T) {
	q := Quote{State: "SP", Fuel: "DIESEL_S10", Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}
	for _, tc := range []struct {
		plan         FleetPlan
		km, num, den int64
		display      string
		cents        int64
	}{
		{FleetPlan{120, 900, 30}, 108000, 36000, 1, "36000.000", 18001800},
		{FleetPlan{1, 1, 30}, 1, 1, 3, "0.333", 167},
		{FleetPlan{1, 1, 60}, 1, 1, 6, "0.167", 83},
		{FleetPlan{1, 1, 1000}, 1, 1, 100, "0.010", 5},
		{FleetPlan{10, 1, 10}, 10, 10, 1, "10.000", 5001},
		{FleetPlan{10000, 1000000, 5}, 10000000000, 20000000000, 1, "20000000000.000", 10001000000000},
	} {
		b, err := q.FleetBudget(tc.plan)
		if err != nil || b.Cents != tc.cents || b.Quote != q || b.Litres != 0 || b.Fleet.FleetPlan != tc.plan ||
			b.Fleet.MonthlyKM != tc.km || b.Fleet.LitresNumerator != tc.num || b.Fleet.LitresDenominator != tc.den || b.Fleet.MonthlyLitres != tc.display {
			t.Errorf("plan %+v produced %+v (%v)", tc.plan, b, err)
		}
	}
	// A rounded display volume of 0.167 would give 84 cents. The exact
	// sixth of one litre costs 83 cents. Huge price numerators must be safe.
	q.Count = math.MaxInt64
	q.Numerator = math.MaxInt64
	q.Denominator = math.MaxInt64 - 2
	b, err := q.FleetBudget(FleetPlan{10000, 1000000, 5})
	if err != nil || b.Cents != 2000000000 {
		t.Fatal("overflow in rational calculation", b, err)
	}
	q.Numerator = 1000000
	q.Denominator = 1
	b, err = q.FleetBudget(FleetPlan{10000, 1000000, 5})
	if err != nil || b.Cents != 2000000000000000 {
		t.Fatal("large aggregate", b, err)
	}
}

func TestFleetBudgetRefusesIncompletePlansAndUnverifiedQuotes(t *testing.T) {
	q := Quote{State: "SP", Fuel: "ETHANOL", Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}
	for _, plan := range []FleetPlan{{0, 1, 10}, {10001, 1, 10}, {1, -1, 10}, {1, 0, 10}, {1, 1000001, 10}, {1, 1, 4}, {1, 1, 1001}, {math.MaxInt64, math.MaxInt64, math.MaxInt64}} {
		if _, err := q.FleetBudget(plan); err != ErrInvalid {
			t.Errorf("accepted %+v", plan)
		}
	}
	for _, mutate := range []func(*Quote){
		func(q *Quote) { q.State = "XX" }, func(q *Quote) { q.Fuel = "CNG" }, func(q *Quote) { q.Count = 1 }, func(q *Quote) { q.End = q.Start }, func(q *Quote) { q.Denominator = 0 }, func(q *Quote) { q.Numerator = 0 },
	} {
		bad := q
		mutate(&bad)
		if _, err := bad.FleetBudget(FleetPlan{120, 900, 30}); err != ErrInvalid {
			t.Error("accepted invalid survey")
		}
	}
}
